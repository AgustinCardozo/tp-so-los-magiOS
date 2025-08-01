package services

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/list"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

// Estado del planificador
var SchedulerState models.EstadoPlanificador = models.EstadoPlanificadorDetenido

func StartScheduler() {
	slog.Debug("El planificador está en estado DETENIDO. Presione Enter para iniciar.")
	fmt.Scanln()
	SchedulerState = models.EstadoPlanificadorActivo
	go longTermScheduler()
	StartLongTermScheduler()
}

func StartLongTermScheduler() {

	models.NotifyLongScheduler <- 1

}

// Planificador de largo plazo - Versión Final
func longTermScheduler() {
	for {
		slog.Debug("LTS: --- Esperando notificación ---")
		<-models.NotifyLongScheduler
		slog.Debug("LTS: Notificación recibida. Iniciando ciclo de planificación.")

		// Procesa la cola de salida
		for models.QueueExit.Size() > 0 {
			FinishProcess()
		}
		models.FinalizationWg.Wait()

		// Comprueba si el sistema debe finalizar
		if areAllQueuesEmpty() {
			slog.Info("Todas las colas de procesos están vacías. Finalizando ejecución del Kernel.")
			close(models.StopScheduler)
			models.Done <- true
			return
		}

		slog.Debug("LTS: Aún hay procesos activos. Iniciando ciclo de admisión a memoria.")

		// Bucle de Admisión con Prioridades Estrictas
		for {
			admittedInThisIteration := false

			// Prioridad 1: Procesar la cola SUSP_READY
			if models.QueueSuspReady.Size() > 0 {
				var admitted bool
				switch models.KernelConfig.NewAlgorithm {
				case "FIFO":
					admitted = mediumScheduleFIFO()
				case "PMCP":
					admitted = mediumScheduleShortestFirst()
				default:
					admitted = mediumScheduleFIFO()
				}
				if admitted {
					admittedInThisIteration = true
				}
			}

			// Prioridad 2: Procesar la cola NEW solo si AMBAS colas de suspendidos están vacías
			// ✅ AQUI VA LA REGLA ADICIONAL Y CRÍTICA
			if !admittedInThisIteration && models.QueueSuspReady.Size() == 0 && models.QueueSuspBlocked.Size() == 0 && models.QueueNew.Size() > 0 {
				if runScheduler() {
					admittedInThisIteration = true
				}
			}

			// Si no se pudo admitir nada en esta iteración (por falta de memoria o candidatos),
			// salimos del bucle para esperar una nueva notificación.
			if !admittedInThisIteration {
				break
			}
		}

		slog.Debug("LTS: Ciclo de admisión finalizado.")

		// Notificar al planificador de corto plazo si hay nuevos procesos listos
		if models.QueueReady.Size() > 0 {
			NotifyToReady()
		}
	}
}

func admitProcess(process *models.PCB, fromQueue *list.ArrayList[*models.PCB]) bool {
	// 1. Verificar si hay espacio en Memoria.
	success, err := requestMemorySpace(process.PID, process.Size)
	if err != nil {
		slog.Error("Error al contactar Memoria para verificar espacio", "PID", process.PID, "error", err)
		return false // Fallo la comunicación
	}
	if !success {
		slog.Debug("Memoria insuficiente para proceso, se mantiene en NEW", "PID", process.PID)
		return false // No hay espacio, no se admitió
	}

	// 2. Si hay espacio, solicitar a Memoria que cargue el PCB y sus instrucciones.
	request := models.MemoryRequest{
		PID:  process.PID,
		Size: process.Size,
		Path: process.PseudocodePath,
	}
	body, err := json.Marshal(request)
	if err != nil {
		slog.Error("Error al serializar MemoryRequest para cargar pcb", "error", err)
		return false
	}
	_, err = client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/cargarpcb", body)
	if err != nil {
		slog.Error("Error enviando request 'cargarpcb' a Memoria", "error", err)
		return false
	}

	// 3. Si todo fue exitoso, mover el proceso de NEW a READY.
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()

	// Es seguro remover de la cola NEW.
	fromQueue.RemoveWhere(func(p *models.PCB) bool { return p.PID == process.PID })

	TransitionState(process, models.EstadoReady)
	AddProcessToReady(process)

	// El proceso fue admitido exitosamente.
	return true
}

func findProcessIndexByPID(queue *list.ArrayList[*models.PCB], pid uint) int {
	for i := 0; i < queue.Size(); i++ {
		p, _ := queue.Get(i)
		if p.PID == pid {
			return i
		}
	}
	return -1 // no encontrado
}

func runScheduler() bool {
	// Esta función ahora devuelve 'true' si un proceso fue admitido exitosamente,
	// y 'false' en caso contrario.
	switch models.KernelConfig.NewAlgorithm {
	case "FIFO":
		return scheduleFIFO()
	case "PMCP":
		return scheduleShortestFirst()
	default:
		slog.Warn("Algoritmo no reconocido, utilizando FIFO por defecto")
		return scheduleFIFO()
	}
}

func scheduleFIFO() bool {
	if models.QueueNew.Size() == 0 {
		return false
	}
	pcb, _ := models.QueueNew.Get(0)
	// Devuelve directamente el resultado de admitProcess.
	return admitProcess(pcb, models.QueueNew)
}

func scheduleShortestFirst() bool {
	if models.QueueNew.Size() == 0 {
		return false
	}

	indexMin := 0
	minProcess, _ := models.QueueNew.Get(0)

	for i := 1; i < models.QueueNew.Size(); i++ {
		proc, _ := models.QueueNew.Get(i)
		if proc.Size < minProcess.Size {
			minProcess = proc
			indexMin = i
		}
	}

	process, _ := models.QueueNew.Get(indexMin)
	// Devuelve directamente el resultado de admitProcess.
	return admitProcess(process, models.QueueNew)
}

// Esta función verifica si todas las colas están vacías
func areAllQueuesEmpty() bool {
	return models.QueueNew.Size() == 0 &&
		models.QueueReady.Size() == 0 &&
		models.QueueExec.Size() == 0 &&
		models.QueueBlocked.Size() == 0 &&
		models.QueueSuspReady.Size() == 0 &&
		models.QueueSuspBlocked.Size() == 0 &&
		models.QueueExit.Size() == 0
}
