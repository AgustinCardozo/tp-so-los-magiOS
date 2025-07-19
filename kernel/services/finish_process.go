package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// FinishProcess es llamado por el Planificador de Largo Plazo.
// Toma un proceso de la cola EXIT, notifica a Memoria que libere sus recursos, loguea métricas y
// notifica de nuevo al LTS por si se liberó espacio para otro proceso.
func FinishProcess() {
	models.QueuesMutex.Lock()
	if models.QueueExit.Size() == 0 {
		models.QueuesMutex.Unlock()
		return
	}
	pcb, err := models.QueueExit.Dequeue()
	models.QueuesMutex.Unlock()

	if err != nil {
		slog.Error(fmt.Sprintf("Error al sacar pcb de QueueExit: %v", err))
		return
	}

	slog.Debug("Iniciando finalización del proceso", "PID", pcb.PID)
	bodyRequest, err := json.Marshal(pcb.PID)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al pasar a formato json el pid para liberar memoria: %v", err))
		return
	}
	url := fmt.Sprintf("http://%s:%d/memoria/liberarpcb", models.KernelConfig.IpMemory, models.KernelConfig.PortMemory)
	slog.Debug("Enviando solicitud a memoria para liberar recursos", "PID", pcb.PID)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(bodyRequest))
	if err != nil {
		slog.Error("Error enviando el PCB a memoria para ser liberado", "error", err)
	} else {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			slog.Info(fmt.Sprintf("## (<%d>) - Finaliza el proceso", pcb.PID))
		} else {
			slog.Warn("Memoria respondió con error al liberar PCB", slog.Int("status", resp.StatusCode))
		}
	}

	// Loguear métricas
	slog.Info(fmt.Sprintf("## PID: (<%d>) - Métricas de estado - NEW_COUNT: %d; NEW_TIME_MS: %d; READY_COUNT: %d; READY_TIME_MS: %d; BLOCKED_COUNT: %d; BLOCKED_TIME_MS: %d; EXEC_COUNT: %d; EXEC_TIME_MS: %d; SUSP_BLOCKED_COUNT: %d; SUSP_BLOCKED_TIME_MS: %d; SUSP_READY_COUNT: %d; SUSP_READY_TIME_MS: %d",
		pcb.PID,
		pcb.ME[models.EstadoNew],
		pcb.MT[models.EstadoNew].Milliseconds(),
		pcb.ME[models.EstadoReady],
		pcb.MT[models.EstadoReady].Milliseconds(),
		pcb.ME[models.EstadoBlocked],
		pcb.MT[models.EstadoBlocked].Milliseconds(),
		pcb.ME[models.EstadoExecuting],
		pcb.MT[models.EstadoExecuting].Milliseconds(),
		pcb.ME[models.EstadoSuspendidoBlocked],
		pcb.MT[models.EstadoSuspendidoBlocked].Milliseconds(),
		pcb.ME[models.EstadoSuspendidoReady],
		pcb.MT[models.EstadoSuspendidoReady].Milliseconds(),
	))

	// Notificar al LTS, ya que la finalización de un proceso puede haber liberado memoria.
	StartLongTermScheduler()
}
