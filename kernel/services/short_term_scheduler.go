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
	if !ok {
		slog.Debug("No hay CPU disponible.")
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
	inicioEjecucion := time.Now()
	result := ExecuteProcess(pcb, cpu)

	tiempoEjecutado := time.Since(inicioEjecucion)

	pcb.Mutex.Lock()
	pcb.PC = result.PC
	// Si el algoritmo escogido es
	if models.KernelConfig.SchedulerAlgorithm == "SJF" || models.KernelConfig.SchedulerAlgorithm == "SRT" {
		pcb.RafagaReal = float32(tiempoEjecutado.Milliseconds())
		// Est(n+1)        =                α          * R(n)           + (1 - α)                      * Est(n)
		pcb.RafagaEstimada = models.KernelConfig.Alpha*pcb.RafagaReal + (1-models.KernelConfig.Alpha)*pcb.RafagaEstimada
	}
	// Remover el proceso de la cola EXEC antes de cambiar de estado
	index := findProcessIndexByPID(models.QueueExec, pcb.PID)
	if index != -1 && result.StatusCodePCB != models.NeedExecuteSyscall && result.StatusCodePCB != models.NeedFinish {
		models.QueueExec.Remove(index)
	}

	pcb.Mutex.Unlock()

	switch result.StatusCodePCB {
	case models.NeedFinish:
		slog.Info(fmt.Sprintf("## (%d) - Terminando ejecución, pasando a EXIT", pcb.PID))
		EndProcess(pcb.PID, "")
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

		//TransitionState(pcb, models.EstadoExit)
		//models.QueueExit.Add(pcb)

	case models.NeedReplan:
		slog.Info(fmt.Sprintf("## (%d) - Replanificando, pasando a READY", pcb.PID))
		TransitionState(pcb, models.EstadoReady)
		AddProcessToReady(pcb)

	case models.NeedInterrupt:
		slog.Info(fmt.Sprintf("## (%d) - Desalojado por algoritmo SJF/SRT, pasando a READY", pcb.PID))
		TransitionState(pcb, models.EstadoReady)
		AddProcessToReady(pcb)

	case models.NeedExecuteSyscall:
		syscallName := result.SyscallRequest.Type

		if syscallName == "IO" {
			go ExecuteIO(result)
			StartLongTermScheduler()
		}

		if syscallName == "DUMP_MEMORY" {
			go ExecuteDUMP(result)
		}

		slog.Info(fmt.Sprintf("## (%d) - Solicitó syscall: %s", result.SyscallRequest.Pid, syscallName))
	}
	// Liberar CPU
	models.ConnectedCpuMap.MarkAsFree(CPUID)

	//select {
	//case models.NotifyReady <- 1:
	//	// Se pudo enviar la notificación
	//default:
	//	// Ya hay una notificación pendiente, no hacemos nada
	//}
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

	slog.Debug("Agregando proceso a READY", "PID", pcb.PID, "Ráfaga estimada", pcb.RafagaEstimada)

	switch models.KernelConfig.SchedulerAlgorithm {
	case "FIFO":
		// En FIFO agrego al final sin ordenar
		models.QueueReady.Add(pcb)

	case "SJF", "SRT": // Inserto ordenadamente en la cola READY, ordenada por Rafaga ascendente
		slog.Debug("Algoritmo", "tipo", models.KernelConfig.SchedulerAlgorithm, "PID", pcb.PID)
		procesoInsertado := false

		for i := 0; i < models.QueueReady.Size(); i++ {
			procesoIterado, _ := models.QueueReady.Get(i)
			slog.Debug("Comparando con proceso en READY", "PID_iterado", procesoIterado.PID, "Ráfaga", procesoIterado.RafagaEstimada)

			if pcb.RafagaEstimada < procesoIterado.RafagaEstimada {
				slog.Debug("Insertando proceso en READY antes de PID", "PID", procesoIterado.PID)
				models.QueueReady.Insert(i, pcb) // Inserto el proceso en la posición i
				procesoInsertado = true
				break
			}
		}

		if !procesoInsertado { // Si no se insertó antes, lo agrego al final
			models.QueueReady.Add(pcb)
		}

		if models.KernelConfig.SchedulerAlgorithm == "SRT" {
			slog.Debug("SRT ACTIVADO")
			//Busca el proceso (PCB) que se esta ejecutando con la mayor rafaga restante estimada
			processToInterrupt := GetPCBConMayorRafagaRestante()

			if processToInterrupt == nil {
				slog.Debug("No hay procesos ejecutándose para interrumpir")
				return
			}

			// Validar que no sea el mismo proceso que acaba de llegar a READY
			if processToInterrupt.PID == pcb.PID {
				slog.Debug("El proceso a interrumpir es el mismo que se intenta encolar, no se interrumpe")
				return
			}
			rafagaRestante := processToInterrupt.RafagaEstimada - processToInterrupt.RafagaReal

			if pcb.RafagaEstimada < rafagaRestante {
				cpu := models.ConnectedCpuMap.GetCPUByPid(processToInterrupt.PID)
				slog.Debug("Interrumpiendo proceso en CPU", "PID", processToInterrupt.PID, "CPU_IP", cpu.Ip, "CPU_Port", cpu.Port)
				SendInterruption(processToInterrupt.PID, cpu.Port, cpu.Ip)
				slog.Debug("INTERRUPCIÓN enviada", "PID_interrumpido", processToInterrupt.PID)
			} else {
				slog.Debug("No se interrumpe, ráfaga del nuevo proceso no es menor", "PID_nuevo", pcb.PID, "Ráfaga nueva", pcb.RafagaEstimada, "Ráfaga restante actual", rafagaRestante)
			}
		}
	}

	NotifyToReady()
}

func NotifyToReady() {
	select {
	case models.NotifyReady <- 1:
	default:
	}
}
