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

func NotifyToMediumScheduler() {
	select {
	case models.NotifyMediumScheduler <- 1:
	default:
	}
}

func MediumTermScheduler() {
	for {
		<-models.NotifyMediumScheduler
		slog.Debug("Planificador de mediano plazo activado.")

		models.QueuesMutex.Lock()
		suspBlockedSize := models.QueueSuspBlocked.Size()
		suspReadySize := models.QueueSuspReady.Size()
		models.QueuesMutex.Unlock()

		if suspReadySize == 0 && suspBlockedSize == 0 {
			continue
		}

		if suspBlockedSize != 0 {
			moveProcessesToSwap()
		}

		if suspReadySize != 0 {
			admitFromSuspendedReady()
		}
	}
}

func moveProcessesToSwap() {
	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	if models.QueueSuspBlocked.Size() == 0 {
		return
	}
	pcb, _ := models.QueueSuspBlocked.Get(0)

	// Soltamos el lock para la llamada bloqueante
	models.QueuesMutex.Unlock()
	slog.Debug("Iniciando solicitud para mover proceso a SWAP", "PID", pcb.PID)
	var request = memoriaModel.PIDRequest{PID: pcb.PID}
	bodyRequest, err := json.Marshal(request)
	if err != nil {
		slog.Error("Error al serializar PID para swap out", "error", err)
		models.QueuesMutex.Lock() // Re-adquirimos el lock antes de salir
		return
	}

	resp, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/swapOut", bodyRequest)

	// Re-adquirimos el lock después de la llamada
	models.QueuesMutex.Lock()

	if err != nil {
		slog.Error("Error enviando el PCB a memoria para swap out", "PID", pcb.PID, "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		slog.Debug("Memoria swapeó el proceso y liberó espacio. Notificando a LTS.", "PID", pcb.PID)
		StartLongTermScheduler()
	} else {
		slog.Warn("Memoria respondió con error al swapear PCB", "PID", pcb.PID, "status", resp.StatusCode)
	}
}

func admitFromSuspendedReady() {
	models.QueuesMutex.Lock()
	if models.QueueSuspReady.Size() == 0 {
		models.QueuesMutex.Unlock()
		return
	}

	var pcbToAdmit *models.PCB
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

func moveSwapToPrincipalMemory(pcb *models.PCB) {
	slog.Debug("Intentando mover proceso de SWAP a Memoria Principal", "PID", pcb.PID)

	err := CheckUserMemoryCapacity(pcb.PID, pcb.Size)
	if err != nil {
		slog.Warn("Memoria insuficiente para des-suspender proceso. Reintentando más tarde.", "PID", pcb.PID)
		StartLongTermScheduler()
		return
	}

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

	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	if resp.StatusCode == http.StatusOK {
		slog.Debug("Memoria des-swapeó el proceso, moviendo a READY", "PID", pcb.PID)
		MoveProcessToStateProtected(pcb.PID, models.EstadoReady)
		NotifyToReady()
	} else {
		slog.Warn("Memoria respondió con error al des-swapear PCB", "PID", pcb.PID, "status", resp.StatusCode)
		MoveProcessToStateProtected(pcb.PID, models.EstadoExit)
		StartLongTermScheduler()
	}
}
