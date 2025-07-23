package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	ioModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
)

// FinishExecIOHandler se encarga de procesar la finalización exitosa de una operación de I/O.
func FinishExecIOHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var req ioModels.DeviceResponse
		err := json.NewDecoder(request.Body).Decode(&req)
		if err != nil {
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		// 1. Marcar el dispositivo como libre. `FinishDevice` encuentra el dispositivo por puerto,
		// lo marca como libre y devuelve el PID que lo estaba usando.
		success, pidThatFinished := services.FinishDevice(req.Port)
		if !success {
			slog.Error("No se encontró el dispositivo para marcar como libre", "port", req.Port)
			// Este es el error "Qué rompimos?". Ocurre si el dispositivo no está en la lista.
			// Nos aseguramos de NO eliminar dispositivos, solo marcarlos como libres.
			http.Error(writer, "Dispositivo no encontrado", http.StatusInternalServerError)
			return
		}

		slog.Debug("Finalización de IO recibida", "pid", pidThatFinished, "device", req.Name)

		// 2. Desbloquear el proceso que terminó su I/O.
		// `UnblockSyscallBlocked` se encarga de moverlo a READY o SUSP_READY.
		if success, errMsg := services.UnblockSyscallBlocked(uint(pidThatFinished)); !success {
			slog.Error("No se pudo desbloquear el proceso que terminó la IO", "pid", pidThatFinished, "error", errMsg)
		}

		// 3. Buscar si hay otro proceso esperando por este tipo de dispositivo y despertar SOLO A UNO.
		slog.Debug("Buscando próximo proceso en espera para el dispositivo", "device_name", req.Name)
		nextPid, found := helpers.GetAndRemoveOnePidForDevice(req.Name)
		if found {
			slog.Debug("Se encontró un proceso en espera. Desbloqueando...", "pid", nextPid, "device", req.Name)
			// Desbloqueamos al siguiente en la cola.
			if success, errMsg := services.UnblockSyscallBlocked(uint(nextPid)); !success {
				slog.Error("No se pudo desbloquear al siguiente proceso en espera", "pid", nextPid, "error", errMsg)
			}
		} else {
			slog.Debug("No hay más procesos esperando por este dispositivo.", "device_name", req.Name)
		}

		// Notificamos a los planificadores por si algún proceso pasó a READY.
		select {
		case models.NotifyReady <- 1:
			// Se pudo enviar la notificación
		default:
			// Ya hay una notificación pendiente, no hacemos nada
		}
		writer.WriteHeader(http.StatusOK)
	}
}

func ProcessNextWaitingDevice(request ioModels.DeviceResponse, writer http.ResponseWriter) {
	pidWaiting, isSuccess := helpers.GetAndRemoveOnePidForDevice(request.Name)

	if isSuccess {
		processNextWaiting(uint(pidWaiting), request, writer)
	}
}

func processNextWaiting(pidWaiting uint, request ioModels.DeviceResponse, writer http.ResponseWriter) {
	slog.Debug(fmt.Sprintf("Se encontró un proceso esperando por el dispositivo [%s]", request.Name))

	pcb, _, isSuccess := services.FindPCBInAnyQueue(uint(pidWaiting))

	if !isSuccess {
		slog.Error(fmt.Sprintf("No se encontró el proceso <%d>. Qué rompimos? :(", pidWaiting))
		http.Error(writer, fmt.Sprintf("No se encontró el proceso <%d>. Qué rompimos? :(", pidWaiting), http.StatusBadRequest)
		return
	}

	var state models.Estado = models.EstadoExit

	if pcb.EstadoActual == models.EstadoBlocked {
		state = models.EstadoReady
	}

	if pcb.EstadoActual == models.EstadoReady {
		state = models.EstadoSuspendidoReady
	}

	_, isSuccess, err := services.MoveProcessToState(pcb.PID, state, false)

	if !isSuccess || err != nil {
		slog.Error(fmt.Sprintf("Se produjo un error al mover el proceso <%d> a la cola <%s>. Qué rompimos? :(", pcb.PID, state))
		http.Error(writer, fmt.Sprintf("Se produjo un error al mover el proceso <%d> a la cola <%s>. Qué rompimos? :(", pcb.PID, state), http.StatusBadRequest)
		return
	}
}
