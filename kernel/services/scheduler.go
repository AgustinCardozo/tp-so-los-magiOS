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
	select {
	case models.NotifyLongScheduler <- 1:
	default:
	}
}

// Planificador de largo plazo
func longTermScheduler() {
	for {
		// 1. Espera una señal para empezar a trabajar.
		<-models.NotifyLongScheduler
		slog.Debug("Planificador de Largo Plazo reactivado.")

		// 2. Bucle de trabajo: sigue activo mientras haya procesos en EXIT.
		// Esto es crucial para procesar todas las finalizaciones en cascada.
		for models.QueueExit.Size() > 0 {
			// Saca y procesa un proceso de la cola EXIT.
			// La llamada a FinishProcess es asíncrona, por lo que este bucle
			// vaciará la cola rápidamente.
			FinishProcess()
		}
		models.FinalizationWg.Wait() // <-- Espera a que todas las goroutines de FinishProcess terminen

		// 3. Comprobación de finalización: SOLO después de vaciar EXIT,
		//    comprobamos si el trabajo ha terminado.
		if areAllQueuesEmpty() {
			slog.Info("Todas las colas de procesos están vacías. Finalizando ejecución del Kernel.")
			models.Done <- true // Envía la señal para terminar el programa.
			return              // Termina la goroutine del planificador.
		}

		// 4. Si no hemos terminado, intentamos admitir nuevos procesos
		//    (esta lógica se mantiene como la tenías).
		if models.QueueSuspReady.Size() > 0 {
			NotifyToMediumScheduler()
			continue // Vuelve al inicio para esperar la próxima señal
		}

		if models.QueueNew.Size() > 0 {
			runScheduler()
		}
	}
}

func admitProcess(process *models.PCB, fromQueue *list.ArrayList[*models.PCB]) {

	success, err := requestMemorySpace(process.PID, process.Size)
	if err != nil {
		slog.Error("Error al contactar Memoria", "PID", process.PID, "error", err)
		return
	}
	if !success {
		slog.Debug("Memoria insuficiente para proceso, se mantiene en NEW", "PID", process.PID)
		// No se remueve de la cola, se mantiene en NEW para reintentar luego
		return
	}
	// Hay espacio → se carga efectivamente el PCB en Memoria
	request := models.MemoryRequest{
		PID:  process.PID,
		Size: process.Size,
		Path: process.PseudocodePath,
	}

	body, err := json.Marshal(request)
	if err != nil {
		slog.Error("Error al serializar MemoryRequest", "error", err)
		return
	}

	_, err = client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/cargarpcb", body)
	if err != nil {
		slog.Error("Error enviando request a Memoria", "error", err)
		return
	}
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()

	index := findProcessIndexByPID(fromQueue, process.PID)
	if index != -1 {
		fromQueue.Remove(index)
	}
	TransitionState(process, models.EstadoReady)
	AddProcessToReady(process)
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

func runScheduler() {
	switch models.KernelConfig.NewAlgorithm {
	case "FIFO":
		scheduleFIFO()
	case "PMCP":
		scheduleShortestFirst()
	default:
		slog.Warn("Algoritmo no reconocido, utilizando FIFO por defecto")
		scheduleFIFO()
	}
}

func scheduleFIFO() {
	if models.QueueNew.Size() == 0 {
		return
	}
	pcb, _ := models.QueueNew.Get(0)
	admitProcess(pcb, models.QueueNew)
}

func scheduleShortestFirst() {
	if models.QueueNew.Size() == 0 {
		return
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
	admitProcess(processPtr, models.QueueNew)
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
