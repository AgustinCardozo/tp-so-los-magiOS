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
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// StartShortTermScheduler inicia el bucle principal del STS.
func StartShortTermScheduler() {
	for {
		<-models.NotifyReady // Espera una notificación para empezar a planificar.
		slog.Debug("Planificador de Corto Plazo notificado")
		SelectToExecute()
	}
}

// SelectToExecute busca CPUs libres y procesos en READY para asignarles trabajo.
func SelectToExecute() {
	for {
		cpu, ok := models.ConnectedCpuMap.GetFirstFree()
		if !ok {
			slog.Debug("No hay CPUs libres. El planificador de corto plazo espera.")
			return // Si no hay CPUs libres, sale y espera una nueva notificación.
		}

		models.QueuesMutex.Lock()
		if models.QueueReady.Size() == 0 {
			models.ConnectedCpuMap.MarkAsFree(strconv.Itoa(cpu.Id)) // Devuelve la CPU al pool.
			models.QueuesMutex.Unlock()
			slog.Debug("No hay procesos en READY. El planificador de corto plazo espera.")
			return // Si no hay procesos en READY, sale.
		}

		pcb, _ := models.QueueReady.Dequeue()
		MoveProcessToStateProtected(pcb.PID, models.EstadoExecuting)
		models.QueuesMutex.Unlock()

		cpu.PIDExecuting = pcb.PID
		models.ConnectedCpuMap.Set(strconv.Itoa(cpu.Id), cpu)

		// Lanza la ejecución en una goroutine para no bloquear el planificador.
		go runProcessInCPU(pcb, *cpu)
	}
}

// runProcessInCPU gestiona la ejecución de un PCB en una CPU y maneja el resultado.
func runProcessInCPU(pcb *models.PCB, cpu cpuModels.CpuN) {
	CPUID := strconv.Itoa(cpu.Id)
	// defer se asegura de que la CPU siempre se libere, pase lo que pase.
	defer func() {
		models.ConnectedCpuMap.MarkAsFree(CPUID)
		slog.Debug("CPU liberada", "cpu_id", CPUID)
		NotifyToReady() // Notifica por si quedó otro proceso en READY.
	}()

	inicioEjecucion := time.Now()
	result := ExecuteProcess(pcb, cpu) // Llamada bloqueante a la CPU.
	tiempoEjecutado := time.Since(inicioEjecucion)

	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	currentPCB, _, found := FindPCBInAnyQueueProtected(pcb.PID)
	if !found || currentPCB.EstadoActual != models.EstadoExecuting {
		slog.Warn("Proceso ya no se encontraba en EXEC al finalizar ráfaga. Posible interrupción o syscall.", "pid", pcb.PID)
		return // El estado ya fue cambiado por otra rutina (ej. syscall), no hacer nada más.
	}

	// Actualizar el PCB con el resultado de la ejecución.
	currentPCB.PC = result.PC
	if models.KernelConfig.SchedulerAlgorithm == "SJF" || models.KernelConfig.SchedulerAlgorithm == "SRT" {
		currentPCB.RafagaReal += float32(tiempoEjecutado.Milliseconds())
		// Recalcular estimación para la próxima ráfaga.
		currentPCB.RafagaEstimada = models.KernelConfig.Alpha*currentPCB.RafagaReal + (1-models.KernelConfig.Alpha)*currentPCB.RafagaEstimada
	}

	// Manejar el motivo de la devolución de la CPU.
	switch result.StatusCodePCB {
	case models.NeedFinish:
		MoveProcessToStateProtected(currentPCB.PID, models.EstadoExit)
		StartLongTermScheduler() // Notificar al LTS que hay un proceso para finalizar.
	case models.NeedReplan, models.NeedInterrupt:
		slog.Info(fmt.Sprintf("## (%d) - Desalojado, pasando a READY", currentPCB.PID))
		MoveProcessToStateProtected(currentPCB.PID, models.EstadoReady)
	case models.NeedExecuteSyscall:
		// La syscall ya cambió el estado del proceso a BLOCKED, aquí no se hace nada más.
		// El servicio de la syscall se encargó de todo.
		slog.Debug("Proceso devuelto por SYSCALL, ya fue manejado.", "pid", currentPCB.PID, "syscall", result.SyscallRequest.Type)
	}
}

// ExecuteProcess envía el PCB a la CPU y espera su devolución.
func ExecuteProcess(pcb *models.PCB, cpu cpuModels.CpuN) models.PCBExecuteRequest {
	var pcbExecute models.PCBExecuteRequest
	pcbExecute.PID = pcb.PID
	pcbExecute.PC = pcb.PC

	bodyRequest, err := json.Marshal(pcbExecute)
	if err != nil {
		slog.Error("Error al serializar PCB para CPU", "error", err)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}

	url := fmt.Sprintf("http://%s:%d/cpu/exec", cpu.Ip, cpu.Port)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(bodyRequest))
	if err != nil {
		slog.Error("Error enviando el PCB a CPU", "cpu_id", cpu.Id, "err", err)
		// Si la CPU se cayó, el proceso debe volver a READY para ser replanificado.
		AddProcessToReady(pcb)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Error("Respuesta inesperada de CPU", "status", resp.StatusCode)
		AddProcessToReady(pcb) // Si la CPU da un error, el proceso vuelve a READY.
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}

	err = json.NewDecoder(resp.Body).Decode(&pcbExecute)
	if err != nil {
		slog.Error("Error al decodificar respuesta de CPU", "error", err)
		AddProcessToReady(pcb) // Si la respuesta es corrupta, el proceso vuelve a READY.
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}

	// Manejo de Syscalls bloqueantes
	if pcbExecute.StatusCodePCB == models.NeedExecuteSyscall {
		if pcbExecute.SyscallRequest.Type == "IO" {
			ExecuteIO(pcbExecute)
		} else if pcbExecute.SyscallRequest.Type == "DUMP_MEMORY" {
			ExecuteDUMP(pcbExecute)
		} else {
			// Syscalls no bloqueantes (INIT_PROC, etc.) se manejan acá
			ExecuteSyscall(pcbExecute.SyscallRequest, nil)
		}
	}

	return pcbExecute
}

// AddProcessToReady es una función pública y segura para añadir un PCB a la cola READY.
func AddProcessToReady(pcb *models.PCB) {
	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()
	MoveProcessToStateProtected(pcb.PID, models.EstadoReady)
}

// AddProcessToReadyProtected es la versión interna que asume que el lock ya está tomado.
// Se encarga de insertar el PCB de forma ordenada según el algoritmo.
func AddProcessToReadyProtected(pcb *models.PCB) {
	switch models.KernelConfig.SchedulerAlgorithm {
	case "FIFO":
		models.QueueReady.Add(pcb)
	case "SJF", "SRT":
		procesoInsertado := false
		for i := 0; i < models.QueueReady.Size(); i++ {
			procesoIterado, _ := models.QueueReady.Get(i)
			if pcb.RafagaEstimada < procesoIterado.RafagaEstimada {
				models.QueueReady.Insert(i, pcb)
				procesoInsertado = true
				break
			}
		}
		if !procesoInsertado {
			models.QueueReady.Add(pcb)
		}

		if models.KernelConfig.SchedulerAlgorithm == "SRT" {
			processToInterrupt := GetPCBConMayorRafagaRestante()
			if processToInterrupt != nil && processToInterrupt.PID != pcb.PID {
				rafagaRestante := processToInterrupt.RafagaEstimada - processToInterrupt.RafagaReal
				if pcb.RafagaEstimada < rafagaRestante {
					cpu := models.ConnectedCpuMap.GetCPUByPid(processToInterrupt.PID)
					if cpu != nil {
						go SendInterruption(processToInterrupt.PID, cpu.Port, cpu.Ip)
					}
				}
			}
		}
	}
}

// NotifyToReady notifica al STS que hay un nuevo proceso en la cola READY.
func NotifyToReady() {
	select {
	case models.NotifyReady <- 1:
	default:
	}
}
