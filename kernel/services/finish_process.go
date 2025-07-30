package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// func FinishProcess(pcb models.PCB) {
func FinishProcess() {
	pcb, err := models.QueueExit.Dequeue()
	if err != nil {
		slog.Error(fmt.Sprintf("Error al sacar pcb de QueueExit, ya que está vacía: %v", err))
		return
	}
	models.FinalizationWg.Add(1)
	go func(p *models.PCB) {
		defer models.FinalizationWg.Done()
		slog.Debug("Iniciando finalización del proceso", "PID", p.PID)
		//Conectarse con memoria y enviar PCB
		bodyRequest, err := json.Marshal(p.PID)
		if err != nil {
			slog.Error(fmt.Sprintf("Error al pasar a formato json el pcb: %v", err))
			return
		}
		url := fmt.Sprintf("http://%s:%d/memoria/liberarpcb", models.KernelConfig.IpMemory, models.KernelConfig.PortMemory)
		resp, err := http.Post(url, "application/json", bytes.NewBuffer(bodyRequest))

		if err != nil {
			slog.Error("Error enviando el PCB a memoria", "pid", p.PID, "error", err)
			// Aquí podrías tener lógica para re-encolar el PCB si la memoria está caída.
		} else {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				slog.Info(fmt.Sprintf("## (<%d>) - Finaliza el proceso", p.PID))
			} else {
				slog.Warn("Memoria respondió con error al liberar PCB", "pid", p.PID, "status", resp.StatusCode)
			}
		}
		//Logear métricas
		slog.Info(fmt.Sprintf("## PID: (<%d>) - Métricas de estado - NEW_COUNT: %d; NEW_TIME_MS: %d; READY_COUNT: %d; READY_TIME_MS: %d; BLOCKED_COUNT: %d; BLOCKED_TIME_MS: %d; EXEC_COUNT: %d; EXEC_TIME_MS: %d; SUSP_BLOCKED_COUNT: %d; SUSP_BLOCKED_TIME_MS: %d; SUSP_READY_COUNT: %d; SUSP_READY_TIME_MS: %d",
			p.PID,
			p.ME[models.EstadoNew],
			p.MT[models.EstadoNew].Milliseconds(),
			p.ME[models.EstadoReady],
			p.MT[models.EstadoReady].Milliseconds(),
			p.ME[models.EstadoBlocked],
			p.MT[models.EstadoBlocked].Milliseconds(),
			p.ME[models.EstadoExecuting],
			p.MT[models.EstadoExecuting].Milliseconds(),
			p.ME[models.EstadoSuspendidoBlocked],
			p.MT[models.EstadoSuspendidoBlocked].Milliseconds(),
			p.ME[models.EstadoSuspendidoReady],
			p.MT[models.EstadoSuspendidoReady].Milliseconds(),
		))
		//Liberar PCB asociado
		slog.Debug("Liberado PCB de la cola de EXIT")
		//Sumar chanel a mediano plazo
		slog.Debug(fmt.Sprintf("NEW: %d, READY: %d, BLOCKED: %d, EXEC: %d, EXIT: %d, SUSPBLOCKED: %d, SUSPREADY: %d", models.QueueNew.Size(), models.QueueReady.Size(), models.QueueBlocked.Size(), models.QueueExec.Size(), models.QueueExit.Size(), models.QueueSuspBlocked.Size(), models.QueueSuspReady.Size()))
	}(pcb)

	//Intentar inicializar un proceso de SUSP READY sino los de NEW
	//Ya lo hace el plani de mediano plazo
	StartLongTermScheduler()

}
