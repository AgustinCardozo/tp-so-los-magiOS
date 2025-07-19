package services

import (
	"fmt"
	"log/slog"
	"sort"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

var SchedulerState models.EstadoPlanificador = models.EstadoPlanificadorDetenido

// StartScheduler es el punto de entrada que espera el "Enter" para comenzar la planificación.
func StartScheduler() {
	slog.Debug("El planificador está en estado DETENIDO. Presione Enter para iniciar.")
	fmt.Scanln() // Espera el Enter del usuario.
	SchedulerState = models.EstadoPlanificadorActivo
	go longTermScheduler()   // Inicia el LTS en su propia goroutine.
	StartLongTermScheduler() // Envía la primera señal para que se active.
}

// StartLongTermScheduler notifica al LTS para que revise las colas. Es seguro llamarla desde cualquier parte.
func StartLongTermScheduler() {
	select {
	case models.NotifyLongScheduler <- 1: // Envía una señal si el canal está libre.
	default: // Si el canal está lleno (ya hay una señal pendiente), no hace nada.
	}
}

// longTermScheduler es el bucle principal del LTS. Se activa solo cuando recibe una notificación.
func longTermScheduler() {
	for {
		<-models.NotifyLongScheduler // Espera una señal para ejecutarse.
		slog.Debug("Planificador de Largo Plazo activado")

		// Prioridad 1: Procesar la finalización de procesos.
		models.QueuesMutex.Lock()
		if models.QueueExit.Size() > 0 {
			models.QueuesMutex.Unlock()
			FinishProcess()
			continue // Vuelve al inicio del bucle para re-evaluar prioridades.
		}
		models.QueuesMutex.Unlock()

		// Prioridad 2: Procesar procesos listos desde suspensión.
		models.QueuesMutex.Lock()
		if models.QueueSuspReady.Size() > 0 {
			models.QueuesMutex.Unlock()
			NotifyToMediumScheduler() // Notifica al MTS para que maneje la des-suspensión.
			continue                  // Vuelve al inicio.
		}
		models.QueuesMutex.Unlock()

		// Prioridad 3: Admitir nuevos procesos si no hay tareas más urgentes.
		admitNewProcess()
	}
}

// admitNewProcess intenta admitir un proceso de la cola NEW a READY.
func admitNewProcess() {
	models.QueuesMutex.Lock()
	if models.QueueNew.Size() == 0 {
		models.QueuesMutex.Unlock()
		return
	}

	var pcbToAdmit *models.PCB
	// Aplicar el algoritmo de ingreso a READY definido en la configuración.
	switch models.KernelConfig.NewAlgorithm {
	case "PMCP": // Proceso Más Chico Primero
		slice := models.QueueNew.GetAll()
		sort.Slice(slice, func(i, j int) bool {
			return slice[i].Size < slice[j].Size
		})
		pcbToAdmit = slice[0]
	default: // FIFO
		pcbToAdmit, _ = models.QueueNew.Get(0)
	}
	models.QueuesMutex.Unlock()

	// Llama a Memoria para validar si hay espacio y crear las estructuras (1 solo paso).
	success, err := requestMemorySpace(pcbToAdmit.PID, pcbToAdmit.Size, pcbToAdmit.PseudocodePath)
	if err != nil {
		slog.Error("Error al contactar Memoria para admitir proceso", "PID", pcbToAdmit.PID, "error", err)
		return
	}
	if !success {
		slog.Debug("Memoria insuficiente para proceso, se mantiene en NEW", "PID", pcbToAdmit.PID)
		return // Si no hay espacio, simplemente no hace nada y espera la próxima activación.
	}

	slog.Info(fmt.Sprintf("Proceso %d admitido en el sistema", pcbToAdmit.PID))

	// Si hubo éxito, mueve el proceso de NEW a READY y notifica al STS.
	models.QueuesMutex.Lock()
	MoveProcessToStateProtected(pcbToAdmit.PID, models.EstadoReady)
	models.QueuesMutex.Unlock()
	NotifyToReady()
}
