package services

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

// NotifyToMediumScheduler notifica al MTS para que se active.
func NotifyToMediumScheduler() {
	select {
	case models.NotifyMediumScheduler <- 1:
	default:
	}
}

// MediumTermScheduler es el bucle principal del MTS.
func MediumTermScheduler() {
	for {
		<-models.NotifyMediumScheduler
		slog.Debug("Planificador de mediano plazo activado.")

		// Tarea 1: Mover procesos de BLOCKED a SUSP_BLOCKED si es necesario.
		// Esta lógica se maneja ahora con el timer individual de cada proceso.

		// Tarea 2: Mover procesos de SUSP_BLOCKED a SWAP.
		moveProcessesToSwap()

		// Tarea 3: Intentar admitir procesos desde SUSP_READY a READY.
		admitFromSuspendedReady()
	}
}

// moveProcessesToSwap toma el primer proceso de SUSP_BLOCKED y le pide a Memoria que lo mueva a SWAP.
func moveProcessesToSwap() {
	models.QueuesMutex.Lock()
	if models.QueueSuspBlocked.Size() == 0 {
		models.QueuesMutex.Unlock()
		return
	}
	// Tomamos el primer proceso de la cola para procesarlo.
	pcb, _ := models.QueueSuspBlocked.Get(0)
	models.QueuesMutex.Unlock()

	slog.Debug("Iniciando solicitud para mover proceso a SWAP", "PID", pcb.PID)
	var request = memoriaModel.PIDRequest{PID: pcb.PID}
	bodyRequest, err := json.Marshal(request)
	if err != nil {
		slog.Error("Error al serializar PID para swap out", "error", err)
		return
	}

	// La llamada a memoria es bloqueante. No mantenemos el lock durante la llamada.
	resp, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/swapOut", bodyRequest)

	if err != nil {
		slog.Error("Error enviando el PCB a memoria para swap out", "PID", pcb.PID, "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		slog.Debug("Memoria swapeó el proceso y liberó espacio. Notificando a LTS.", "PID", pcb.PID)
		// Al liberar memoria, notificamos al LTS para que intente admitir nuevos procesos.
		StartLongTermScheduler()
	} else {
		slog.Warn("Memoria respondió con error al swapear PCB", "PID", pcb.PID, "status", resp.StatusCode)
		// Si la memoria falla, podría ser un error grave. Por ahora lo logueamos.
	}
}

// admitFromSuspendedReady intenta mover un proceso de SUSP_READY a READY.
func admitFromSuspendedReady() {
	models.QueuesMutex.Lock()
	if models.QueueSuspReady.Size() == 0 {
		models.QueuesMutex.Unlock()
		return
	}

	var pcbToAdmit *models.PCB
	// Aplicar algoritmo de admisión
	switch models.KernelConfig.NewAlgorithm {
	case "PMCP":
		slice := models.QueueSuspReady.GetAll()
		sort.Slice(slice, func(i, j int) bool {
			return slice[i].Size < slice[j].Size
		})
		pcbToAdmit = slice[0]
	default: // FIFO
		pcbToAdmit, _ = models.QueueSuspReady.Get(0)
	}
	models.QueuesMutex.Unlock()

	moveSwapToPrincipalMemory(pcbToAdmit)
}

// moveSwapToPrincipalMemory se comunica con Memoria para traer un proceso de SWAP a memoria principal.
func moveSwapToPrincipalMemory(pcb *models.PCB) {
	slog.Debug("Intentando mover proceso de SWAP a Memoria Principal", "PID", pcb.PID)

	// Aquí usamos el flujo de un solo paso: le pedimos a memoria que cargue desde SWAP.
	// Memoria internamente validará si tiene espacio.
	request := memoriaModel.PIDRequest{PID: pcb.PID}
	bodyRequest, err := json.Marshal(request)
	if err != nil {
		slog.Error("Error al serializar PID para swap in", "error", err)
		return
	}

	resp, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/swapIn", bodyRequest)
	if err != nil {
		slog.Error("Error enviando el PCB a memoria para swap in", "PID", pcb.PID, "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		slog.Debug("Memoria des-swapeó el proceso, moviendo a READY", "PID", pcb.PID)
		models.QueuesMutex.Lock()
		MoveProcessToStateProtected(pcb.PID, models.EstadoReady)
		models.QueuesMutex.Unlock()
		NotifyToReady()
	} else {
		// Si la memoria no pudo (ej. por falta de espacio), logueamos y el proceso se queda en SUSP_READY.
		slog.Warn("Memoria no pudo des-swapear el PCB, reintentando más tarde", "PID", pcb.PID, "status", resp.StatusCode)
	}
}
