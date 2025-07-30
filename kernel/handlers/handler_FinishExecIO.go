package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	ioModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
)

// FinishExecIOHandler se encarga de procesar la finalización exitosa de una operación de E/S.
func FinishExecIOHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var req ioModels.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		models.SchedulerMutex.Lock()

		// 1. Libera el dispositivo y obtiene el PID del proceso que terminó.
		success, pidThatFinished := services.FinishDevice(req.Port)
		if !success {
			slog.Error("No se encontró el dispositivo para marcar como libre", "port", req.Port)
			models.SchedulerMutex.Unlock()
			http.Error(writer, "Dispositivo no encontrado", http.StatusInternalServerError)
			return
		}

		slog.Debug("Finalización de IO recibida", "pid", pidThatFinished, "device", req.Name)

		// 2. Mueve el proceso que terminó su I/O y verifica si pasó a READY.
		var processMovedToReady bool
		if ok, moved, errMsg := services.UnblockSyscallBlocked(uint(pidThatFinished)); !ok {
			slog.Error("No se pudo desbloquear el proceso que terminó la IO", "pid", pidThatFinished, "error", errMsg)
		} else {
			processMovedToReady = moved
		}

		// 3. Busca si hay otro proceso esperando por este tipo de dispositivo.
		slog.Debug("Buscando próximo proceso en espera para el dispositivo", "device_name", req.Name)
		nextPid, found := helpers.GetAndRemoveOnePidForDevice(req.Name)
		if !found {
			slog.Debug("No hay más procesos esperando por este dispositivo.", "device_name", req.Name)
			models.SchedulerMutex.Unlock()

			if processMovedToReady {
				services.NotifyToReady()
			}
			writer.WriteHeader(http.StatusOK)
			return
		}

		slog.Info("Iniciando E/S para el siguiente proceso en espera", "pid", nextPid, "device", req.Name)
		pcb, _, pcbFound := services.FindPCBInAnyQueue(uint(nextPid))

		if !pcbFound {
			slog.Error("No se pudo encontrar el PCB del proceso en espera", "pid", nextPid)
			models.SchedulerMutex.Unlock()
			if processMovedToReady {
				services.NotifyToReady()
			}
			writer.WriteHeader(http.StatusOK)
			return
		}

		// Esto previene que el planificador de CP lo mueva a EXEC por error.
		if pcb.EstadoActual != models.EstadoBlocked {
			slog.Warn("Proceso en espera de IO no estaba en BLOCKED. Corrigiendo estado.", "pid", pcb.PID, "estado_actual", pcb.EstadoActual)
			services.MoveProcessToState(pcb.PID, models.EstadoBlocked, false)
		}

		deviceToUse, deviceIndex, deviceFound := models.ConnectedDeviceList.Find(func(d ioModels.Device) bool {
			return d.Name == req.Name && d.IsFree
		})

		if !deviceFound {
			slog.Error("No se encontró un dispositivo libre, aunque debería haber uno.", "device_name", req.Name)
			models.SchedulerMutex.Unlock()
			if processMovedToReady {
				services.NotifyToReady()
			}
			writer.WriteHeader(http.StatusOK)
			return
		}

		deviceToUse.IsFree = false
		deviceToUse.PID = uint(nextPid)
		if err := models.ConnectedDeviceList.Set(deviceIndex, deviceToUse); err != nil {
			slog.Error("Error al actualizar el estado del dispositivo", "error", err)
			models.SchedulerMutex.Unlock()
			if processMovedToReady {
				services.NotifyToReady()
			}
			writer.WriteHeader(http.StatusOK)
			return
		}

		sleepTime, err := strconv.Atoi(pcb.LastSyscallParams[1])
		if err != nil {
			services.EndProcess(pcb, "Error en parámetros de IO")
			models.SchedulerMutex.Unlock()
			if processMovedToReady {
				services.NotifyToReady()
			}
			writer.WriteHeader(http.StatusOK)
			return
		}

		models.SchedulerMutex.Unlock()

		go services.DispatchIORequest(uint(nextPid), sleepTime, deviceToUse)

		if processMovedToReady {
			services.NotifyToReady()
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
