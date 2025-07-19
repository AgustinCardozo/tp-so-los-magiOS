package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	ioModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
)

func FinishExecIOHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var req ioModels.DeviceResponse
		err := json.NewDecoder(request.Body).Decode(&req)
		if err != nil {
			slog.Warn("Error al decodificar PID desde IO", "error", err)
			http.Error(writer, "PID inválido", http.StatusBadRequest)
			return
		}

		isSuccess, pid := services.FinishDevice(req.Port)
		if !isSuccess {
			slog.Error("Error al liberar el dispositivo", "port", req.Port)
			http.Error(writer, "Error interno al liberar dispositivo", http.StatusInternalServerError)
			return
		}

		slog.Debug("Solicitud de finalización de IO recibida", "pid", pid, "motivo", req.Reason)
		services.UnblockSyscallBlocked(uint(pid))
		ProcessNextWaitingDevice(req.Name, writer)
		writer.WriteHeader(http.StatusOK)
	}
}

func ProcessNextWaitingDevice(deviceName string, writer http.ResponseWriter) {
	pidWaiting, found := helpers.GetAndRemoveOnePidForDevice(deviceName)
	if !found {
		slog.Debug("No hay más procesos esperando por el dispositivo", "device", deviceName)
		return
	}

	slog.Debug("Se encontró un proceso esperando por el dispositivo", "pid", pidWaiting, "device", deviceName)
	pcb, _, pcbFound := services.FindPCBInAnyQueue(uint(pidWaiting))
	if !pcbFound {
		slog.Error("No se encontró el PCB del proceso que esperaba la IO", "pid", pidWaiting)
		return
	}

	// **CORRECCIÓN CLAVE:** Pasar la syscall guardada en el PCB, que es del tipo correcto.
	services.ExecuteIO(pcb.LastSyscallRequest)
}
