package services

import (
	"fmt"
	"log/slog"
	"sort"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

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

func longTermScheduler() {
	for {
		<-models.NotifyLongScheduler
		slog.Debug("Planificador de Largo Plazo activado")

		models.QueuesMutex.Lock()
		if models.QueueExit.Size() > 0 {
			models.QueuesMutex.Unlock()
			FinishProcess()
			continue
		}
		models.QueuesMutex.Unlock()

		models.QueuesMutex.Lock()
		if models.QueueSuspReady.Size() > 0 {
			models.QueuesMutex.Unlock()
			NotifyToMediumScheduler()
			continue
		}
		models.QueuesMutex.Unlock()

		admitNewProcess()
	}
}

func admitNewProcess() {
	models.QueuesMutex.Lock()
	if models.QueueNew.Size() == 0 {
		models.QueuesMutex.Unlock()
		return
	}

	var pcbToAdmit *models.PCB
	switch models.KernelConfig.NewAlgorithm {
	case "PMCP":
		slice := models.QueueNew.GetAll()
		sort.Slice(slice, func(i, j int) bool {
			return slice[i].Size < slice[j].Size
		})
		pcbToAdmit = slice[0]
	default: // FIFO
		pcbToAdmit, _ = models.QueueNew.Get(0)
	}
	models.QueuesMutex.Unlock()

	success, err := requestMemorySpace(pcbToAdmit.PID, pcbToAdmit.Size, pcbToAdmit.PseudocodePath)
	if err != nil {
		slog.Error("Error al contactar Memoria para admitir proceso", "PID", pcbToAdmit.PID, "error", err)
		return
	}
	if !success {
		slog.Debug("Memoria insuficiente para proceso, se mantiene en NEW", "PID", pcbToAdmit.PID)
		return
	}

	slog.Info(fmt.Sprintf("Proceso %d admitido en el sistema", pcbToAdmit.PID))

	models.QueuesMutex.Lock()
	MoveProcessToStateProtected(pcbToAdmit.PID, models.EstadoReady)
	models.QueuesMutex.Unlock()
	NotifyToReady()
}
