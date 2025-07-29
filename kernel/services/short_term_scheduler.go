package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	cpuModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// INICIA PLANIFICADOR DE CORTO PLAZO
func StartShortTermScheduler() {
	for {
		<-models.NotifyReady // Espera bloqueado hasta recibir señal
		if models.PlanningMutex.TryLock() {
			// Bucle para llenar todas las CPUs libres
			for models.QueueReady.Size() > 0 {
				ok := SelectToExecute()
				if !ok {
					break
				}
			}
			models.PlanningMutex.Unlock() // Liberamos cuando terminamos la ola.
		}
	}
}

// Se activa cuando hay un proceso en la cola de READY.
// 1.Busca una CPU libre -> 2. aca un proceso de la cola de READY -> 3.Trnasiciona el estado a EXEC -> 4.Marca CPU como ocupada
// 5. Ejecuta el proceso en otra Goroutine -> 6. Al finalizar el proceso (o ser interrumpido), libera la CPU
func SelectToExecute() bool {
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()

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

	// LOG DE DEPURACIÓN AÑADIDO
	//slog.Info("--- SelectToExecute ---", "Decidiendo qué ejecutar. Cola READY actual", models.QueueReady.GetAll())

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
	result := ExecuteProcess(pcb, cpu) // Ejecuta en CPU y obtiene el resultado
	// Flags para decidir a qué planificadores notificar DESPUÉS de liberar el lock.
	var notifyLTS bool = false

	// Se adquiere el lock principal para modificar el estado del sistema de forma segura.
	models.SchedulerMutex.Lock()

	// Actualizar PC y métricas (dentro del lock para consistencia)
	pcb.Mutex.Lock()
	pcb.PC = result.PC
	if models.KernelConfig.SchedulerAlgorithm == "SJF" || models.KernelConfig.SchedulerAlgorithm == "SRT" {
		// Siempre se acumula el tiempo que estuvo efectivamente en la CPU
		pcb.RafagaReal += result.ExecutionTimeMs
		// ¡La estimación de la *próxima* ráfaga solo se recalcula si el proceso cede la CPU voluntariamente (por IO o EXIT).
		if result.StatusCodePCB == models.NeedExecuteSyscall || result.StatusCodePCB == models.NeedFinish {
			// Ahora que la ráfaga terminó, usamos la RafagaReal acumulada para la nueva estimación
			pcb.RafagaEstimada = models.KernelConfig.Alpha*pcb.RafagaReal + (1-models.KernelConfig.Alpha)*pcb.RafagaEstimada
			// Y reseteamos el contador de la ráfaga real para la próxima vez que entre a EXEC
			pcb.RafagaReal = 0
		}
	}

	pcb.Mutex.Unlock()

	// Manejar el resultado de la ejecución
	switch result.StatusCodePCB {
	case models.NeedExecuteSyscall:
		slog.Info(fmt.Sprintf("## (%d) - Solicitó syscall: %s", result.SyscallRequest.Pid, result.SyscallRequest.Type))

		shouldExit := false // Flag para saber si la syscall causa finalización
		if result.SyscallRequest.Type == "IO" {
			// Capturamos el resultado de ExecuteIO
			shouldExit = ExecuteIO(pcb, result.SyscallRequest)
		}
		if result.SyscallRequest.Type == "DUMP_MEMORY" {
			ExecuteDUMP(pcb, result.SyscallRequest)
		}

		// Si ExecuteIO nos dijo que el dispositivo no existe, finalizamos el proceso.
		if shouldExit {
			slog.Info(fmt.Sprintf("## (%d) - Terminando por syscall inválida, pasando a EXIT", pcb.PID))
			endProcess_unsafe(pcb, "Syscall de I/O a dispositivo inexistente")
			notifyLTS = true
		}

	case models.NeedFinish:
		slog.Info(fmt.Sprintf("## (%d) - Terminando ejecución, pasando a EXIT", pcb.PID))
		endProcess_unsafe(pcb, "Finalización solicitada por el proceso")
		notifyLTS = true

	case models.NeedReplan, models.NeedInterrupt:
		slog.Info(fmt.Sprintf("## (%d) - Replanificando/Desalojado, pasando a READY", pcb.PID))
		models.QueueExec.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })
		TransitionState(pcb, models.EstadoReady)
		AddProcessToReady(pcb)
	}

	models.ConnectedCpuMap.MarkAsFree(CPUID)
	models.SchedulerMutex.Unlock()
	// Notificaciones seguras: Se realizan después de que el lock ha sido liberado para evitar deadlocks.
	if notifyLTS {
		StartLongTermScheduler()
	}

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
		// LOG DE DEPURACIÓN AÑADIDO
		//slog.Info("--- AddProcessToReady ---", "PID a agregar", pcb.PID, "Cola READY ANTES", models.QueueReady.GetAll())

		models.QueueReady.Add(pcb)

		// LOG DE DEPURACIÓN AÑADIDO
		//slog.Info("--- AddProcessToReady ---", "PID agregado", pcb.PID, "Cola READY DESPUÉS", models.QueueReady.GetAll())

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

// HandleIO gestiona una solicitud de IO, validando la existencia del dispositivo.
func HandleIO(pcb *models.PCB, syscallRequest models.SyscallRequest) {

	pcb.LastSyscallParams = syscallRequest.Values
	deviceName := syscallRequest.Values[0]

	// Validamos PRIMERO si existe CUALQUIER instancia del dispositivo solicitado en el sistema.
	_, _, deviceExists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name
	})

	// Si no existe ninguna, el proceso debe ir a EXIT.
	if !deviceExists {
		slog.Error(fmt.Sprintf("Dispositivo de IO '%s' no encontrado en el sistema. Finalizando proceso.", deviceName), "PID", pcb.PID)
		// Llamamos a EndProcess para mover el proceso a EXIT y notificar al planificador.
		EndProcess(pcb, "Intento de uso de dispositivo de IO inexistente")
		return // Importante terminar la ejecución aquí.
	}

	// Si el dispositivo existe, continuamos con la lógica normal para ver si hay uno libre.
	device, deviceIndex, isFree := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name && d.IsFree
	})

	if !isFree {
		slog.Debug(fmt.Sprintf("Dispositivo %s ocupado, PID %d en espera", deviceName, pcb.PID))
		helpers.AddPidForDevice(deviceName, int(pcb.PID))
		return
	}

	// Hay un dispositivo libre, asignarlo y despachar.
	slog.Debug(fmt.Sprintf("Dispositivo %s libre, asignando a PID %d", deviceName, pcb.PID))
	device.IsFree = false
	device.PID = pcb.PID
	err := models.ConnectedDeviceList.Set(deviceIndex, device)
	if err != nil {
		slog.Error("error al actualizar el estado del dispositivo", "error", err)
		EndProcess(pcb, "Error interno del Kernel al asignar dispositivo")
		return
	}

	sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
	go DispatchIORequest(pcb.PID, sleepTime, device)
}

func NotifyToReady() {
	select {
	case models.NotifyReady <- 1:
	default:
	}
}
