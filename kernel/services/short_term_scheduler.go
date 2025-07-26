package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"

	cpuModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// INICIA PLANIFICADOR DE CORTO PLAZO
func StartShortTermScheduler() {
	for {
		<-models.NotifyReady // Espera bloqueado hasta recibir señal
		for models.QueueReady.Size() > 0 {
			ok := SelectToExecute()
			if !ok {
				slog.Debug("No se pudo seleccionar ningún proceso para ejecutar.")
				break // Si no hay CPU libre, salgo del for interno y espero nueva señal
			}
		}
	}
}

// Se activa cuando hay un proceso en la cola de READY.
// 1.Busca una CPU libre -> 2. aca un proceso de la cola de READY -> 3.Trnasiciona el estado a EXEC -> 4.Marca CPU como ocupada
// 5. Ejecuta el proceso en otra Goroutine -> 6. Al finalizar el proceso (o ser interrumpido), libera la CPU
func SelectToExecute() bool {
	slog.Debug("Buscando CPU libre para ejecutar proceso...")
	// Buscamos una CPU disponible para ejecutar nuestro proceso
	cpu, ok := models.ConnectedCpuMap.GetFirstFree()

	// Si no hay CPU libre Y el algoritmo es SRT, verificamos si podemos desalojar a alguien
	if !ok && models.KernelConfig.SchedulerAlgorithm == "SRT" {

		// Obtenemos el proceso más corto de la cola READY
		procesoMasCortoEnReady, err := models.QueueReady.Get(0) // La cola ya está ordenada
		if err != nil {
			return false // No hay procesos en READY, no hacemos nada
		}

		// Buscamos al proceso en ejecución con la ráfaga restante más larga
		processToInterrupt := GetPCBConMayorRafagaRestante()
		if processToInterrupt == nil {
			return false // No hay nadie ejecutando para interrumpir
		}

		rafagaRestante := processToInterrupt.RafagaEstimada - processToInterrupt.RafagaReal

		slog.Debug("SRT: No hay CPU libre. Verificando desalojo.", "proceso_nuevo", procesoMasCortoEnReady.PID, "estimacion_nuevo", procesoMasCortoEnReady.RafagaEstimada)
		slog.Debug("SRT: Comparando.", "proceso_en_cpu", processToInterrupt.PID, "rafaga_restante", rafagaRestante)

		// Si el proceso en CPU ya terminó su ráfaga (o está a punto de), no tiene sentido desalojarlo.
		if rafagaRestante <= 0 {
			slog.Debug("SRT: No se desaloja porque al proceso en CPU no le queda ráfaga.")
			return false // No se puede desalojar
		}

		// Si el proceso más corto en READY es más corto que lo que le falta al que está en EXEC...
		if procesoMasCortoEnReady.RafagaEstimada < rafagaRestante {
			slog.Warn("SRT: DECISIÓN: ¡Interrumpir!", "proceso_a_desalojar", processToInterrupt.PID)
			cpuAInterrumpir := models.ConnectedCpuMap.GetCPUByPid(processToInterrupt.PID)
			if cpuAInterrumpir != nil { // Asegurarse que la CPU fue encontrada
				SendInterruption(processToInterrupt.PID, cpuAInterrumpir.Port, cpuAInterrumpir.Ip)
			} else {
				slog.Error("SRT: No se encontró la CPU para el proceso a desalojar", "pid", processToInterrupt.PID)
			}
			return false // No ejecutamos nada ahora, esperamos la interrupción
		}
	}

	if !ok {
		slog.Debug("No hay CPU disponible y no se puede desalojar.")
		return false // No hay CPU libre, no se puede ejecutar un proceso
	}

	pcb, err := models.QueueReady.Get(0)

	if err != nil {
		slog.Warn("Error obteniendo proceso de la cola READY:", "error", err)
		return false //Error al obtener el proceso
	}
	//Lo saca de la cola READY. Ya está listo para ejecutarse.
	models.QueueReady.Remove(0)
	TransitionState(pcb, models.EstadoExecuting)
	//Lo pasamos a la cola de EXECUTING
	models.QueueExec.Add(pcb)

	CPUID := assignProcessToCPU(pcb, cpu)

	go runProcessInCPU(pcb, *cpu, CPUID)

	return true
}

// Asigna el proceso a la CPU
func assignProcessToCPU(pcb *models.PCB, cpu *cpuModels.CpuN) string {
	cpu.PIDExecuting = pcb.PID
	CPUID := strconv.Itoa(cpu.Id)
	models.ConnectedCpuMap.Set(CPUID, cpu)

	slog.Debug("CPU marcada como ocupada", "cpu_id", cpu.Id, "pid", cpu.PIDExecuting)
	slog.Debug("Asignando proceso a CPU", "pid", pcb.PID, "cpu_id", cpu.Id)
	return CPUID
}

func runProcessInCPU(pcb *models.PCB, cpu cpuModels.CpuN, CPUID string) {
	result := ExecuteProcess(pcb, cpu)
	pcb.Mutex.Lock()
	pcb.PC = result.PC
	// Si el algoritmo escogido es SJF o SRT, se actualiza la ráfaga
	if models.KernelConfig.SchedulerAlgorithm == "SJF" || models.KernelConfig.SchedulerAlgorithm == "SRT" {
		pcb.RafagaReal = result.ExecutionTimeMs
		// Est(n+1) = α * R(n) + (1 - α) * Est(n)
		pcb.RafagaEstimada = models.KernelConfig.Alpha*pcb.RafagaReal + (1-models.KernelConfig.Alpha)*pcb.RafagaEstimada
	}
	pcb.Mutex.Unlock()

	switch result.StatusCodePCB {
	case models.NeedFinish:
		slog.Info(fmt.Sprintf("## (%d) - Terminando ejecución, pasando a EXIT", pcb.PID))
		EndProcess(pcb, "Finalización solicitada por el proceso")
		if size := helpers.HasMoreThanOnePidWaiting(); size {
			pidWaiting, _, isSuccess := helpers.GetAndRemoveAnyWaitingPid()
			if isSuccess {
				isSuccess, errorMessage := UnblockSyscallBlocked(uint(pidWaiting))
				if !isSuccess {
					slog.Error(errorMessage)
					panic(errorMessage)
				}
			}
		}

	case models.NeedReplan:
		slog.Info(fmt.Sprintf("## (%d) - Replanificando, pasando a READY", pcb.PID))
		TransitionState(pcb, models.EstadoReady)
		AddProcessToReady(pcb)

	case models.NeedInterrupt:
		slog.Info(fmt.Sprintf("## (%d) - Desalojado por algoritmo SJF/SRT, pasando a READY", pcb.PID))
		TransitionState(pcb, models.EstadoReady)
		AddProcessToReady(pcb)

	case models.NeedExecuteSyscall:
		slog.Info(fmt.Sprintf("## (%d) - Solicitó syscall: %s", result.SyscallRequest.Pid, result.SyscallRequest.Type))

		// 1. Mover el proceso a BLOCKED de forma síncrona.
		_, _, err := MoveProcessToState(pcb.PID, models.EstadoBlocked, false)
		if err != nil {
			slog.Error("Error crítico al mover proceso a BLOCKED antes de IO", "pid", pcb.PID, "error", err)
			EndProcess(pcb, "Error interno del planificador")
			break // Salimos del switch
		}

		// 2. Lanzar la operación de larga duración en una gorutina.
		if result.SyscallRequest.Type == "IO" {
			go ExecuteIO(pcb, result.SyscallRequest)
		}

		if result.SyscallRequest.Type == "DUMP_MEMORY" {
			go ExecuteDUMP(pcb, result.SyscallRequest)
		}
	}

	// Liberar CPU. Esto se ejecuta inmediatamente después del cambio de estado.
	models.ConnectedCpuMap.MarkAsFree(CPUID)
	NotifyToReady()
}

func ExecuteProcess(pcb *models.PCB, cpu cpuModels.CpuN) models.PCBExecuteRequest {
	var pcbExecute models.PCBExecuteRequest
	pcbExecute.PID = pcb.PID
	pcbExecute.PC = pcb.PC

	//Prepara el Request a Json para envíar a cpu
	bodyRequest, err := json.Marshal(pcbExecute)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al pasar a formato json el pcb: %v", err))
		return models.PCBExecuteRequest{}
	}

	//Envía a CPU
	url := fmt.Sprintf("http://%s:%d/cpu/exec", cpu.Ip, cpu.Port)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(bodyRequest))
	if err != nil {
		slog.Error("Error enviando el PCB", "ip", cpu.Ip, "port", cpu.Port, "err", err)
		models.ConnectedCpuMap.MarkAsFree(fmt.Sprint(cpu.Id))
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}
	defer resp.Body.Close()

	//Recibe PID y motivo de terminación de ejecución. (Verifica status HTTP)
	if resp.StatusCode != http.StatusOK {
		slog.Error("Respuesta inesperada de CPU", "status", resp.StatusCode)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}
	//Decodificar respuesta JSON
	err = json.NewDecoder(resp.Body).Decode(&pcbExecute)
	if err != nil {
		slog.Error("Error al decodificar el cuerpo de la respuesta de CPU:", "error", err)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}
	return pcbExecute
}

// Actualiza el estado de un proceso, su LOG y sus metricas.
func TransitionState(pcb *models.PCB, newState models.Estado) {
	oldState := pcb.EstadoActual

	if oldState == newState && pcb.EstadoActual != models.EstadoExit {
		slog.Warn(fmt.Sprintf("## (%d) El proceso ya está en el estado %s, no se realiza la transición.", pcb.PID, newState))
		return
	}

	pcb.Mutex.Lock()
	defer pcb.Mutex.Unlock()

	// Actualiza tiempo sólo si UltimoCambio fue inicializado (no es cero)
	if !pcb.UltimoCambio.IsZero() {
		duration := time.Since(pcb.UltimoCambio)
		pcb.MT[oldState] += duration
	}
	// Incrementa en 1 la cantidad de veces que el proceso estuvo en el estado anterior
	pcb.ME[newState]++

	//Log de cambio de estado
	slog.Info(fmt.Sprintf("## (%d) Pasa del estado %s al estado %s", pcb.PID, oldState, newState))

	//Registramos el cambio en las metricas
	pcb.EstadoActual = newState
	pcb.UltimoCambio = time.Now()
}

func StartSuspensionTimer(pcb *models.PCB) {
	slog.Debug("Timer iniciado para posible suspensión de proceso", "PID", pcb.PID)

	time.Sleep(time.Duration(models.KernelConfig.SuspensionTime) * time.Millisecond)

	//pcb.Mutex.Lock()
	//defer pcb.Mutex.Unlock()

	// Si todavía está en estado BLOCKED, debe pasar a SUSP.BLOCKED
	if pcb.EstadoActual == models.EstadoBlocked {
		// Pasamos a SUSP.BLOCKED
		slog.Info(fmt.Sprintf("## (%d) - Proceso pasa a SUSP.BLOCKED", pcb.PID))
		TransitionState(pcb, models.EstadoSuspendidoBlocked)

		index := findProcessIndexByPID(models.QueueBlocked, pcb.PID)
		if index != -1 {
			models.QueueBlocked.Remove(index)
		}

		models.QueueSuspBlocked.Add(pcb)
		NotifyToMediumScheduler()
	}
}

func AddProcessToReady(pcb *models.PCB) {
	pcb.Mutex.Lock()
	defer pcb.Mutex.Unlock() // Desbloquea el mutex al final de la función

	switch models.KernelConfig.SchedulerAlgorithm {
	case "FIFO":
		// En FIFO agrego al final sin ordenar
		models.QueueReady.Add(pcb)

	case "SJF", "SRT": // Inserto ordenadamente en la cola READY, ordenada por Rafaga ascendente
		procesoInsertado := false
		for i := 0; i < models.QueueReady.Size(); i++ {
			procesoIterado, _ := models.QueueReady.Get(i)
			if pcb.RafagaEstimada < procesoIterado.RafagaEstimada {
				models.QueueReady.Insert(i, pcb) // Inserto el proceso en la posición i
				procesoInsertado = true
				break
			}
		}

		if !procesoInsertado { // Si no se insertó antes, lo agrego al final
			models.QueueReady.Add(pcb)
		}

		NotifyToReady()
	}
}

func NotifyToReady() {
	select {
	case models.NotifyReady <- 1:
	default:
	}
}
