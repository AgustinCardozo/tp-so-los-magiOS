package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	cpuModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

// INICIA PLANIFICADOR DE CORTO PLAZO
func StartShortTermScheduler() {
	for {
		// select permite a la goroutine esperar en múltiples canales a la vez.
		select {
		case <-models.NotifyReady:
			// Si llega una notificación, procesa la cola READY.
			// (Aquí va tu lógica original para llamar a SelectToExecute, etc.)
			for models.QueueReady.Size() > 0 {
				ok := SelectToExecute()
				if !ok {
					break
				}
			}

		case <-models.StopScheduler:
			// Si llega la señal de detención, la goroutine termina.
			slog.Debug("Planificador de corto plazo detenido.")
			return
		}
	}
}

// SelectToExecute decide qué proceso ejecutar o si debe interrumpir uno existente.
// Es la función central del planificador de corto plazo.
func SelectToExecute() bool {
	// Variables para guardar la decisión de interrupción.
	var (
		interrupt      bool = false
		pidToInterrupt uint
		cpuPort        int
		cpuIp          string
	)

	// --- INICIO DE LA SECCIÓN CRÍTICA ---
	// Tomamos el lock para leer el estado del sistema y decidir.
	models.SchedulerMutex.Lock()

	// Si no hay procesos listos para ejecutar, no hay nada que hacer.
	if models.QueueReady.Size() == 0 {
		models.SchedulerMutex.Unlock()
		return false
	}

	// Buscamos una CPU libre.
	cpu, cpuIsFree := models.ConnectedCpuMap.GetFirstFree()

	// CASO 1: HAY CPU LIBRE
	if cpuIsFree {
		pcb, err := models.QueueReady.Get(0)
		if err != nil {
			slog.Warn("Error obteniendo proceso de la cola READY:", "error", err)
			models.SchedulerMutex.Unlock()
			return false
		}

		// Movemos el proceso de READY a EXEC.
		models.QueueReady.Remove(0)
		TransitionState(pcb, models.EstadoExecuting)
		pcb.ExecutionStartTime = time.Now()
		models.QueueExec.Add(pcb)

		CPUID := assignProcessToCPU(pcb, cpu)

		// Liberamos el lock ANTES de iniciar la goroutine que hará la llamada de red.
		models.SchedulerMutex.Unlock()

		go runProcessInCPU(pcb, *cpu, CPUID)
		return true // Se planificó un proceso.
	}

	// CASO 2: NO HAY CPU LIBRE, PERO EL ALGORITMO ES SRT (preemptivo)
	if !cpuIsFree && models.KernelConfig.SchedulerAlgorithm == "SRT" {
		procesoMasCortoEnReady, err := models.QueueReady.Get(0) // La cola ya está ordenada
		if err != nil {
			models.SchedulerMutex.Unlock()
			return false // No hay procesos en READY.
		}

		processToInterrupt := GetPCBConMayorRafagaRestante()
		if processToInterrupt != nil {
			// Calcula el tiempo que el proceso ya ha ejecutado en esta ráfaga
			tiempoEjecutado := float32(time.Since(processToInterrupt.ExecutionStartTime).Milliseconds())
			rafagaRestante := processToInterrupt.RafagaEstimada - tiempoEjecutado

			if procesoMasCortoEnReady.RafagaEstimada < rafagaRestante {
				cpuAInterrumpir := models.ConnectedCpuMap.GetCPUByPid(processToInterrupt.PID)
				if cpuAInterrumpir != nil && !cpuAInterrumpir.PendingInterruption {
					// Guardamos la decisión y los datos necesarios.
					interrupt = true
					pidToInterrupt = processToInterrupt.PID
					cpuPort = cpuAInterrumpir.Port
					cpuIp = cpuAInterrumpir.Ip

					// 2. ESTABLECER el flag para bloquear otras decisiones idénticas.
					cpuAInterrumpir.PendingInterruption = true
				}
			}
		}
	}

	// Liberamos el lock después de tomar la decisión.
	models.SchedulerMutex.Unlock()
	// --- FIN DE LA SECCIÓN CRÍTICA ---

	// --- ACCIÓN FUERA DEL LOCK ---
	// Si se decidió interrumpir, hacemos la llamada de red ahora.
	if interrupt {
		slog.Info(fmt.Sprintf("## (%d) - Desalojado por algoritmo SJF/SRT", pidToInterrupt))
		slog.Warn("SRT: DECISIÓN: ¡Interrumpir!", "proceso_a_desalojar", pidToInterrupt)
		SendInterruption(pidToInterrupt, cpuPort, cpuIp)
	}

	// Devolvemos false porque no se planificó un nuevo proceso,
	// solo (posiblemente) se envió una interrupción.
	return false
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
	models.SchedulerMutex.Lock() // Tomamos el lock para todas las transiciones

	pcb.PC = result.PC
	if (models.KernelConfig.SchedulerAlgorithm == "SJF" || models.KernelConfig.SchedulerAlgorithm == "SRT") &&
		result.StatusCodePCB != models.NeedInterrupt && result.StatusCodePCB != models.NeedReplan {
		// 1. Guardamos la estimación anterior (Est(n)) antes de que se modifique.
		estimacionAnterior := pcb.RafagaEstimada

		// 2. Actualizamos la ráfaga real (R(n)) con el valor que retornó la CPU.
		pcb.RafagaReal = result.ExecutionTimeMs

		// 3. Calculamos la nueva estimación (Est(n+1)) usando la estimación ANTERIOR.
		pcb.RafagaEstimada = models.KernelConfig.Alpha*pcb.RafagaReal + (1-models.KernelConfig.Alpha)*estimacionAnterior

		// DEBUG (Opcional pero recomendado) Agrega un log para depurar y verificar los valores.
		slog.Info("SJF Estimate updated", "PID", pcb.PID, "OldEst", estimacionAnterior, "RealBurst", pcb.RafagaReal, "NewEst", pcb.RafagaEstimada)
	}

	switch result.StatusCodePCB {
	case models.NeedReplan, models.NeedInterrupt:
		// Si el proceso fue desalojado por SRT, debemos actualizar su ráfaga
		// estimada para que represente el tiempo que realmente le quedaba.
		if models.KernelConfig.SchedulerAlgorithm == "SRT" && result.StatusCodePCB == models.NeedInterrupt {
			// Calculamos el tiempo que el proceso ya ejecutó en esta ráfaga.
			tiempoEjecutado := float32(time.Since(pcb.ExecutionStartTime).Milliseconds())
			// Calculamos la ráfaga restante.
			rafagaRestante := pcb.RafagaEstimada - tiempoEjecutado

			// Nos aseguramos de que la ráfaga restante no sea negativa.
			if rafagaRestante < 0 {
				rafagaRestante = 0
			}

			// Log de depuración (muy útil para verificar que funciona).
			slog.Debug("SRT: Proceso desalojado, actualizando ráfaga a tiempo restante.", "PID", pcb.PID, "EstimacionAnterior", pcb.RafagaEstimada, "TiempoRestante", rafagaRestante)

			// ¡La corrección clave! Actualizamos la ráfaga estimada del PCB.
			pcb.RafagaEstimada = rafagaRestante
		}

		slog.Info(fmt.Sprintf("## (%d) - Replanificando/Desalojado, pasando a READY", pcb.PID))
		MoveProcessToState(pcb.PID, models.EstadoReady, false)
	case models.NeedFinish:
		slog.Info(fmt.Sprintf("## (%d) - Terminando ejecución, pasando a EXIT", pcb.PID))
		EndProcess(pcb, "Finalización solicitada por el proceso")
	case models.NeedExecuteSyscall:
		slog.Info(fmt.Sprintf("## (%d) - Solicitó syscall: %s", result.SyscallRequest.Pid, result.SyscallRequest.Type))

		if result.SyscallRequest.Type == "IO" {
			// 1. Mueve el proceso al estado BLOCKED.
			movedPCB, success, err := MoveProcessToState(pcb.PID, models.EstadoBlocked, false)
			if !success || err != nil {
				slog.Error("Error al mover proceso a BLOCKED por IO, finalizando...", "pid", pcb.PID, "error", err)
				EndProcess(pcb, "Error de estado interno")
			} else {
				// 2. Loguea el motivo de bloqueo (Log obligatorio). [cite: 66]
				slog.Info(fmt.Sprintf("## (%d) - Bloqueado por IO: %s", movedPCB.PID, result.SyscallRequest.Values[0]))

				// 3. Inicia el temporizador que eventualmente suspenderá el proceso.
				StartSuspensionTimer(movedPCB)

				// 4. Despacha la operación de I/O al dispositivo.
				HandleIO(movedPCB, result.SyscallRequest)
			}
		}
		if result.SyscallRequest.Type == "DUMP_MEMORY" {
			ExecuteDUMP(pcb, result.SyscallRequest)
		}
	}

	// Limpiamos el flag de interrupción pendiente junto con el estado de la CPU.
	cpuToUpdate, found := models.ConnectedCpuMap.Get(CPUID)
	if found { // Es mejor verificar con la variable booleana 'found'
		cpuToUpdate.PendingInterruption = false
	}

	models.ConnectedCpuMap.MarkAsFree(CPUID)
	models.SchedulerMutex.Unlock()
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

	// Se lanza el temporizador en una nueva goroutine para no bloquear al planificador.
	go func() {
		time.Sleep(time.Duration(models.KernelConfig.SuspensionTime) * time.Millisecond)

		models.SchedulerMutex.Lock()
		defer models.SchedulerMutex.Unlock()

		if pcb.EstadoActual == models.EstadoBlocked {
			index := findProcessIndexByPID(models.QueueBlocked, pcb.PID)
			if index != -1 {
				models.QueueBlocked.Remove(index)
			}
			models.QueueSuspBlocked.Add(pcb)
			TransitionState(pcb, models.EstadoSuspendidoBlocked)

			// --- INICIO DE LA CORRECCIÓN ---
			// Notificamos a Memoria que debe mover este proceso a SWAP.
			// El proceso PERMANECE en la cola SuspBlocked.
			triggerSwapOut(pcb)
			// --- FIN DE LA CORRECCIÓN ---
		}
	}()
}

func triggerSwapOut(pcb *models.PCB) {
	slog.Debug("Iniciando solicitud de SWAP OUT para proceso", "PID", pcb.PID)

	var request = memoriaModel.PIDRequest{PID: pcb.PID}
	bodyRequest, err := json.Marshal(request)
	if err != nil {
		slog.Error("Error al serializar PIDRequest para swap out", "PID", pcb.PID, "error", err)
		return
	}

	// Se hace en una goroutine para no bloquear el scheduler
	go func() {
		resp, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/swapOut", bodyRequest)
		if err != nil {
			slog.Error("Error enviando solicitud de swap out a Memoria", "PID", pcb.PID, "error", err)
			return
		}
		defer resp.Body.Close()
		slog.Debug("Memoria confirmó recepción de solicitud de swap out", "PID", pcb.PID, "status", resp.StatusCode)
	}()
}

func AddProcessToReady(pcb *models.PCB) {
	switch models.KernelConfig.SchedulerAlgorithm {
	case "FIFO":
		models.QueueReady.Add(pcb)

	case "SJF", "SRT":
		// 1. Añadimos el nuevo proceso al final, sin lógica manual.
		models.QueueReady.Add(pcb)

		// 2. Obtenemos una copia de todos los procesos en la cola READY.
		allReadyProcesses := models.QueueReady.GetAll()

		// 3. Ordenamos la copia usando la función nativa de Go
		sort.Slice(allReadyProcesses, func(i, j int) bool {
			// Criterio: Ráfaga estimada más corta primero.
			return allReadyProcesses[i].RafagaEstimada < allReadyProcesses[j].RafagaEstimada
		})

		// 4. Reemplazamos la cola vieja por la nueva, ya ordenada.
		models.QueueReady.SetAll(allReadyProcesses)
		////DEBUG
		pids := make([]string, len(allReadyProcesses))
		for i, p := range allReadyProcesses {
			pids[i] = fmt.Sprintf("PID:%d RafagaEstimada:%f", p.PID, p.RafagaEstimada)
		}
		slog.Info("Cola READY reordenada", "procesos", strings.Join(pids, ", "))
	}
	NotifyToReady()
}

func HandleIO(pcb *models.PCB, syscallRequest models.SyscallRequest) {
	//models.SchedulerMutex.Lock()

	pcb.LastSyscallParams = syscallRequest.Values
	deviceName := syscallRequest.Values[0]

	// Verificar si existe al menos un dispositivo con el nombre solicitado
	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name
	})
	if !exists {
		slog.Error("Dispositivo de IO no encontrado en el sistema. Finalizando proceso.", "PID", pcb.PID, "device", deviceName)
		EndProcess(pcb, "Dispositivo de IO no encontrado")
		return
	}

	device, deviceIndex, isFree := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name && d.IsFree
	})

	if !isFree {
		slog.Debug(fmt.Sprintf("Dispositivo %s ocupado, PID %d en espera", deviceName, pcb.PID))
		helpers.AddPidForDevice(deviceName, int(pcb.PID))
		return
	}

	slog.Debug(fmt.Sprintf("Dispositivo %s libre, asignando a PID %d", deviceName, pcb.PID))
	device.IsFree = false
	device.PID = pcb.PID
	err := models.ConnectedDeviceList.Set(deviceIndex, device)
	if err != nil {
		slog.Error("Error al actualizar dispositivo", "device", deviceName, "error", err)
		return
	}

	sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
	//models.SchedulerMutex.Unlock()
	go DispatchIORequest(pcb.PID, sleepTime, device)
}

func NotifyToReady() {
	// Usamos un select con default para que el envío no sea bloqueante.
	select {
	case models.NotifyReady <- 1:
	default:
	}
}
