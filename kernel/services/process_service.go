package services

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/list"
)

func GetProcess(pid uint) *models.PCB {
	pcb, _, exists := FindPCBInAnyQueue(pid)

	if !exists {
		slog.Error(fmt.Sprintf("No se encontro el  proceso <%d>", pid))
		return &models.PCB{}
	}

	return pcb
}
func FindPCBInAnyQueue(pid uint) (*models.PCB, *list.ArrayList[*models.PCB], bool) {
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()
	return findPCBInAnyQueue_unsafe(pid)

}

// Busca un PCB y devuelve el PCB y la cola donde se encontró.
func findPCBInAnyQueue_unsafe(pid uint) (*models.PCB, *list.ArrayList[*models.PCB], bool) {
	queuesToSearch := []struct {
		queue *list.ArrayList[*models.PCB]
	}{
		{models.QueueNew},
		{models.QueueReady},
		{models.QueueExec},
		{models.QueueBlocked},
		{models.QueueSuspReady},
		{models.QueueSuspBlocked},
		{models.QueueExit},
	}

	for _, q := range queuesToSearch {
		// Itera directamente sobre los items, ya que estamos en un contexto seguro
		items := q.queue.GetAll() // Esto ahora solo copia el slice
		for _, pcb := range items {
			if pcb.PID == pid {
				return pcb, q.queue, true
			}
		}
	}

	return nil, nil, false
}

// GetQueuesState recolecta el estado actual de todas las colas de planificación.
// Retorna un mapa donde la clave es el nombre de la cola y el valor es una lista de PCBInfo.
func GetQueuesState() map[string][]models.ProcessResponse {
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()
	queuesState := make(map[string][]models.ProcessResponse)

	// Definimos las colas con sus nombres para facilitar la iteración y el mapeo.
	// El orden aquí puede reflejar el orden lógico de tu sistema.
	queues := []struct {
		Name  string
		Queue *list.ArrayList[*models.PCB]
	}{
		{"QueueNew", models.QueueNew},
		{"QueueReady", models.QueueReady},
		{"QueueExec", models.QueueExec},
		{"QueueBlocked", models.QueueBlocked},
		{"QueueSuspReady", models.QueueSuspReady},
		{"QueueSuspBlocked", models.QueueSuspBlocked},
		{"QueueExit", models.QueueExit},
	}

	for _, q := range queues {
		pcbsInQueue := make([]models.ProcessResponse, 0)
		allPCBs := q.Queue.GetAll() // Asumo que GetAll() es un metodo seguro y retorna una copia del slice interno.
		if allPCBs == nil {
			slog.Warn("Kernel: GetAll() de cola retornó nil. Puede indicar un problema en ArrayList.", slog.String("queue", q.Name))
			continue
		}

		for _, pcb := range allPCBs {
			pcbsInQueue = append(pcbsInQueue, models.ProcessResponse{
				Pid:          pcb.PID,
				EstadoActual: pcb.EstadoActual,
			})
		}
		queuesState[q.Name] = pcbsInQueue
		slog.Debug(fmt.Sprintf("Kernel: Recolectada información de la cola %s. PCBs: %d", q.Name, len(pcbsInQueue)))
	}

	return queuesState
}

// AddProcessToQueue añade un PCB a la cola correspondiente según el estado especificado en ProcessRequest.
// Retorna true si se añadió con éxito, false en caso contrario (ej. estado inválido).
func AddProcessToQueue(pid uint, estado models.Estado) (bool, error) {
	// Crea un nuevo PCB a partir de la solicitud.
	// Puedes inicializar otros campos del PCB aquí si son obligatorios.
	newPCB := &models.PCB{
		PID:            pid,
		EstadoActual:   estado,
		ParentPID:      -1,
		PC:             0,
		ME:             make(map[models.Estado]int),
		MT:             make(map[models.Estado]time.Duration),
		UltimoCambio:   time.Now(),
		PseudocodePath: "test",
		Size:           256,
		RafagaEstimada: float32(models.KernelConfig.InitialEstimate),
	}

	var targetQueue *list.ArrayList[*models.PCB]
	var queueName string

	// Determina la cola de destino basándose en el EstadoActual
	switch estado {
	case models.EstadoNew:
		targetQueue = models.QueueNew
		queueName = "QueueNew"
	case models.EstadoReady:
		targetQueue = models.QueueReady
		queueName = "QueueReady"
	case models.EstadoExecuting:
		targetQueue = models.QueueExec
		queueName = "QueueExec"
	case models.EstadoBlocked:
		targetQueue = models.QueueBlocked
		queueName = "QueueBlocked"
	case models.EstadoSuspendidoReady:
		targetQueue = models.QueueSuspReady
		queueName = "QueueSuspReady"
	case models.EstadoSuspendidoBlocked:
		targetQueue = models.QueueSuspBlocked
		queueName = "QueueSuspBlocked"
	case models.EstadoExit:
		// Antes de mover el proceso a la cola de EXIT, lo limpiamos de las listas de espera de IO.
		helpers.RemovePidFromAllWaitingLists(int(pid))
		targetQueue = models.QueueExit
		queueName = "QueueExit"
	default:
		slog.Error("Kernel: Estado de PCB inválido especificado para añadir a cola",
			"pid", pid, slog.String("estado", string(estado)))
		return false, fmt.Errorf("estado de PCB inválido: %s", estado)
	}

	if existingPCB, _, found := FindPCBInAnyQueue(pid); found {
		slog.Warn("Kernel: Intento de añadir PCB que ya existe en el sistema.",
			"pid", pid, slog.String("estado_existente", string(existingPCB.EstadoActual)),
			slog.String("estado_solicitado", string(estado)))
		return false, fmt.Errorf("el PCB con PID %d ya existe en el estado %s", pid, existingPCB.EstadoActual)
	}

	// Añadir el PCB a la cola de destino
	if queueName == "QueueReady" {
		AddProcessToReady(newPCB)
	} else {
		targetQueue.Add(newPCB)
	}

	slog.Debug(fmt.Sprintf("Kernel: PCB %d añadido a la cola %s.", pid, queueName),
		"pid", pid, slog.String("estado_destino", string(estado)))

	return true, nil
}

// MoveProcessToState mueve un PCB de su cola actual a la cola del nuevo estado.
// ESTA FUNCIÓN ES AHORA ATÓMICA Y EFICIENTE.
// ASUME QUE EL SchedulerMutex YA ESTÁ BLOQUEADO POR QUIEN LA LLAMA.
func MoveProcessToState(pid uint, nuevoEstado models.Estado, needIncrementPC bool) (*models.PCB, bool, error) {
	pcbToMove, currentQueue, found := findPCBInAnyQueue_unsafe(pid)
	if !found {
		slog.Warn("Kernel: Intento de mover PCB no encontrado", "pid", pid, "new_estado", string(nuevoEstado))
		return nil, false, fmt.Errorf("proceso con PID %d no encontrado en ninguna cola", pid)
	}

	if pcbToMove.EstadoActual == nuevoEstado {
		slog.Warn("Kernel: Intento de mover PCB a su mismo estado actual", "pid", pid, "estado", string(nuevoEstado))
		// No es un error, simplemente no hay nada que hacer.
		return pcbToMove, true, nil
	}

	// 1. Remover el PCB de su cola actual.
	// La operación es segura porque estamos dentro de la protección del SchedulerMutex.
	currentQueue.RemoveWhere(func(p *models.PCB) bool {
		return p.PID == pid
	})

	// 2. Actualizar el estado y las métricas del PCB.
	TransitionState(pcbToMove, nuevoEstado)

	// 3. Añadir el PCB a la cola de destino.
	switch nuevoEstado {
	case models.EstadoReady:
		AddProcessToReady(pcbToMove)
	case models.EstadoNew:
		models.QueueNew.Add(pcbToMove)
	case models.EstadoExecuting:
		models.QueueExec.Add(pcbToMove)
	case models.EstadoBlocked:
		models.QueueBlocked.Add(pcbToMove)
	case models.EstadoSuspendidoReady:
		models.QueueSuspReady.Add(pcbToMove)
	case models.EstadoSuspendidoBlocked:
		models.QueueSuspBlocked.Add(pcbToMove)
	case models.EstadoExit:
		models.QueueExit.Add(pcbToMove)
	default:
		// En caso de un estado inválido, revertimos la operación para no perder el PCB.
		currentQueue.Add(pcbToMove)
		slog.Error("Kernel: Intento de mover PCB a un estado desconocido, revirtiendo.", "pid", pid, "estado_desconocido", string(nuevoEstado))
		return nil, false, fmt.Errorf("estado de destino inválido: %s", nuevoEstado)
	}

	slog.Debug("Kernel: PCB movido exitosamente.", "pid", pid, "destino", string(nuevoEstado))

	return pcbToMove, true, nil
}

func TransitionState(pcb *models.PCB, newState models.Estado) {
	oldState := pcb.EstadoActual

	if oldState == newState && pcb.EstadoActual != models.EstadoExit {
		return
	}

	pcb.Mutex.Lock()
	defer pcb.Mutex.Unlock()

	// Solo actualizamos las métricas si venimos de un estado anterior válido.
	if oldState != "" {
		// Actualiza el tiempo transcurrido en el estado anterior.
		if !pcb.UltimoCambio.IsZero() {
			duration := time.Since(pcb.UltimoCambio)
			pcb.MT[oldState] += duration
		}
		// Incrementa el contador de entradas para el nuevo estado.
		pcb.ME[newState]++
	}

	slog.Info(fmt.Sprintf("## (%d) Pasa del estado %s al estado %s", pcb.PID, oldState, newState))

	// Finalmente, actualizamos el estado y el timestamp del cambio.
	pcb.EstadoActual = newState
	pcb.UltimoCambio = time.Now()
}
