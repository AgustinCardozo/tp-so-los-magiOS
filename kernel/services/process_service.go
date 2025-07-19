package services

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/list"
)

// GetProcess busca un PCB por su PID en cualquier cola de forma segura.
func GetProcess(pid uint) *models.PCB {
	models.QueuesMutex.RLock()
	defer models.QueuesMutex.RUnlock()
	pcb, _, exists := FindPCBInAnyQueueProtected(pid)
	if !exists {
		slog.Error(fmt.Sprintf("No se encontro el proceso <%d>", pid))
		return &models.PCB{}
	}
	return pcb
}

// FindPCBInAnyQueue busca un PCB en cualquier cola de forma segura.
func FindPCBInAnyQueue(pid uint) (*models.PCB, *list.ArrayList[*models.PCB], bool) {
	models.QueuesMutex.RLock()
	defer models.QueuesMutex.RUnlock()
	return FindPCBInAnyQueueProtected(pid)
}

// FindPCBInAnyQueueProtected es la versión interna que asume que el lock ya fue adquirido.
func FindPCBInAnyQueueProtected(pid uint) (*models.PCB, *list.ArrayList[*models.PCB], bool) {
	queuesToSearch := []*list.ArrayList[*models.PCB]{
		models.QueueNew, models.QueueReady, models.QueueExec,
		models.QueueBlocked, models.QueueSuspReady, models.QueueSuspBlocked, models.QueueExit,
	}
	for _, queue := range queuesToSearch {
		pcb, _, found := queue.Find(func(p *models.PCB) bool { return p.PID == pid })
		if found {
			return pcb, queue, true
		}
	}
	return nil, nil, false
}

// GetQueuesState devuelve una instantánea del estado de todas las colas.
func GetQueuesState() map[string][]models.ProcessResponse {
	models.QueuesMutex.RLock()
	defer models.QueuesMutex.RUnlock()

	queuesState := make(map[string][]models.ProcessResponse)
	queues := map[string]*list.ArrayList[*models.PCB]{
		"QueueNew":         models.QueueNew,
		"QueueReady":       models.QueueReady,
		"QueueExec":        models.QueueExec,
		"QueueBlocked":     models.QueueBlocked,
		"QueueSuspReady":   models.QueueSuspReady,
		"QueueSuspBlocked": models.QueueSuspBlocked,
		"QueueExit":        models.QueueExit,
	}

	for name, q := range queues {
		pcbsInQueue := make([]models.ProcessResponse, 0)
		allPCBs := q.GetAll()
		for _, pcb := range allPCBs {
			pcbsInQueue = append(pcbsInQueue, models.ProcessResponse{
				Pid:          pcb.PID,
				EstadoActual: pcb.EstadoActual,
			})
		}
		queuesState[name] = pcbsInQueue
	}
	return queuesState
}

// MoveProcessToState es la versión PÚBLICA y segura para mover un proceso de estado.
func MoveProcessToState(pid uint, nuevoEstado models.Estado) (*models.PCB, bool, error) {
	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()
	return MoveProcessToStateProtected(pid, nuevoEstado)
}

// MoveProcessToStateProtected mueve un proceso entre colas. Asume que el lock ya fue adquirido.
func MoveProcessToStateProtected(pid uint, nuevoEstado models.Estado) (*models.PCB, bool, error) {
	pcbToMove, currentQueue, found := FindPCBInAnyQueueProtected(pid)
	if !found {
		return nil, false, fmt.Errorf("proceso con PID %d no encontrado para mover", pid)
	}

	if pcbToMove.EstadoActual == nuevoEstado {
		return pcbToMove, true, nil
	}

	index := -1
	for i := 0; i < currentQueue.Size(); i++ {
		p, _ := currentQueue.Get(i)
		if p.PID == pid {
			index = i
			break
		}
	}
	if index != -1 {
		currentQueue.Remove(index)
	} else {
		return nil, false, fmt.Errorf("inconsistencia: proceso %d no pudo ser removido de su cola", pid)
	}

	TransitionState(pcbToMove, nuevoEstado)

	// Añadir a la nueva cola
	var targetQueue *list.ArrayList[*models.PCB]
	switch nuevoEstado {
	case models.EstadoNew:
		targetQueue = models.QueueNew
	case models.EstadoReady:
		AddProcessToReadyProtected(pcbToMove)
		return pcbToMove, true, nil
	case models.EstadoExecuting:
		targetQueue = models.QueueExec
	case models.EstadoBlocked:
		targetQueue = models.QueueBlocked
	case models.EstadoSuspendidoReady:
		targetQueue = models.QueueSuspReady
	case models.EstadoSuspendidoBlocked:
		targetQueue = models.QueueSuspBlocked
	case models.EstadoExit:
		targetQueue = models.QueueExit
	default:
		currentQueue.Add(pcbToMove) // Devolver a la cola original en caso de error
		return nil, false, fmt.Errorf("estado de destino inválido: %s", nuevoEstado)
	}
	targetQueue.Add(pcbToMove)
	return pcbToMove, true, nil
}

// TransitionState actualiza el estado y las métricas de un PCB.
func TransitionState(pcb *models.PCB, newState models.Estado) {
	oldState := pcb.EstadoActual
	if oldState == newState {
		return
	}

	if !pcb.UltimoCambio.IsZero() {
		duration := time.Since(pcb.UltimoCambio)
		pcb.MT[oldState] += duration
	}
	pcb.ME[newState]++
	slog.Info(fmt.Sprintf("## (%d) Pasa del estado %s al estado %s", pcb.PID, oldState, newState))
	pcb.EstadoActual = newState
	pcb.UltimoCambio = time.Now()
}

// EndProcess inicia la finalización de un proceso, moviéndolo a la cola EXIT.
func EndProcess(pid uint, reason string) {
	slog.Debug(fmt.Sprintf("[%d] Finaliza el proceso - Motivo: %s", pid, reason))
	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	pcb, _, exists := FindPCBInAnyQueueProtected(pid)
	if !exists {
		slog.Error("No se encontró al proceso para finalizarlo", "pid", pid)
		return
	}

	if pcb.EstadoActual == models.EstadoExit {
		return
	}

	MoveProcessToStateProtected(pcb.PID, models.EstadoExit)
	StartLongTermScheduler()
}

// BlockedProcess mueve un proceso a BLOCKED y lanza el timer de suspensión.
func BlockedProcess(pid uint, reason string) {
	models.QueuesMutex.Lock()

	pcb, currentQueue, exists := FindPCBInAnyQueueProtected(pid)
	if !exists {
		slog.Error("Se intentó bloquear un proceso que no existe", "pid", pid)
		models.QueuesMutex.Unlock()
		return
	}
	if currentQueue != models.QueueExec {
		slog.Error("Se intentó bloquear un proceso que no estaba en EXEC", "pid", pid, "estado_actual", pcb.EstadoActual)
		models.QueuesMutex.Unlock()
		return
	}

	MoveProcessToStateProtected(pid, models.EstadoBlocked)
	models.QueuesMutex.Unlock()

	slog.Info(fmt.Sprintf("## (%d) - Bloqueado por: %s", pid, reason))

	go StartSuspensionTimer(pcb)
}

// AddProcessToQueue es la versión PÚBLICA y segura para añadir un nuevo proceso al sistema.
func AddProcessToQueue(pid uint, estado models.Estado) (bool, error) {
	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	if _, _, found := FindPCBInAnyQueueProtected(pid); found {
		return false, fmt.Errorf("el PCB con PID %d ya existe", pid)
	}

	newPCB := &models.PCB{
		PID:          pid,
		EstadoActual: estado,
		UltimoCambio: time.Now(),
		ME:           make(map[models.Estado]int),
		MT:           make(map[models.Estado]time.Duration),
	}

	var targetQueue *list.ArrayList[*models.PCB]
	switch newPCB.EstadoActual {
	case models.EstadoNew:
		targetQueue = models.QueueNew
	case models.EstadoReady:
		AddProcessToReadyProtected(newPCB)
		return true, nil
	// ... (otros estados si fueran necesarios al crear)
	default:
		return false, fmt.Errorf("estado de creación de PCB inválido: %s", newPCB.EstadoActual)
	}
	targetQueue.Add(newPCB)
	return true, nil
}
