package services

import (
	"fmt"
	"log/slog"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/list"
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
	select {
	case models.NotifyLongScheduler <- 1:
	default:
	}
}

// Planificador de largo plazo
func longTermScheduler() {
	for {
		<-models.NotifyLongScheduler
		slog.Debug("Planificador de Largo Plazo activo")
		for {
			//1. Finalizar procesos pendientes en EXIT
			if models.QueueExit.Size() > 0 {
				FinishProcess()
				continue
			}

			// 2. Procesos suspendidos listos tienen prioridad
			if models.QueueSuspReady.Size() > 0 {
				NotifyToMediumScheduler()
				continue
			}

			//3. Caso especial: si hay un proceso en NEW se lo admite directamente
			if models.QueueNew.Size() == 1 {
				pcb, _ := models.QueueNew.Get(0)
				process := pcb
				err := admitProcess(process, models.QueueNew)
				// Si no pudo ser admitido por falta de memoria, salgo del ciclo interno
				if err != nil && err.Error() == "memoria insuficiente" {
					break
				}
				continue
			}

			// 4. Planificación normal (algoritmo configurado)
			if models.QueueNew.Size() > 1 {
				prevSize := models.QueueNew.Size()
				admitted := runScheduler()
				// Si no se admitió ningún proceso, salgo del ciclo interno
				if !admitted && models.QueueNew.Size() == prevSize {
					break
				}
				continue
			}
			break
		}
	}
}

func admitProcess(process *models.PCB, fromQueue *list.ArrayList[*models.PCB]) error {
	// Verificar si el proceso es demasiado grande para la memoria disponible
	if process.Size > 256 { // Si el proceso es más grande que toda la memoria
		slog.Error("Proceso demasiado grande para la memoria disponible, finalizando", "PID", process.PID, "Size", process.Size)
		index := findProcessIndexByPID(fromQueue, process.PID)
		if index != -1 {
			fromQueue.Remove(index)
		}
		TransitionState(process, models.EstadoExit)
		models.QueueExit.Add(process)
		slog.Info(fmt.Sprintf("## PID: %d - Proceso demasiado grande, se manda a finalizar.", process.PID))
		return nil
	}

	err := requestMemorySpace(process.PID, process.Size, process.PseudocodePath)
	if err != nil {
		slog.Warn("Memoria insuficiente para proceso", "PID", process.PID, "error", err)
		// Si no se puede reservar memoria, el proceso se queda en NEW para esperar
		// Solo se manda a EXIT si es demasiado grande para la memoria total
		if process.Size > 256 {
			index := findProcessIndexByPID(fromQueue, process.PID)
			if index != -1 {
				fromQueue.Remove(index)
			}
			TransitionState(process, models.EstadoExit)
			models.QueueExit.Add(process)
			slog.Info(fmt.Sprintf("## PID: %d - Proceso demasiado grande, se manda a finalizar.", process.PID))
			return nil
		} else {
			slog.Debug("Proceso se queda en NEW esperando memoria disponible", "PID", process.PID)
			return fmt.Errorf("memoria insuficiente")
		}
	}
	index := findProcessIndexByPID(fromQueue, process.PID)
	if index != -1 {
		fromQueue.Remove(index)
	}
	TransitionState(process, models.EstadoReady)
	AddProcessToReady(process)

	// Le mandamos una señal al PCP que notifica que hay un proceso en ready, si ya tiene la señal en 1 no hacemos nada.
	select {
	case models.NotifyReady <- 1:
	default:
	}
	return nil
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
	process := pcb
	err := admitProcess(process, models.QueueNew)
	return err == nil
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
	processPtr := process
	err := admitProcess(processPtr, models.QueueNew)
	return err == nil
}
