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

func FinishExecIOHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var req ioModels.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		models.SchedulerMutex.Lock()

		success, pidThatFinished := services.FinishDevice(req.Port)
		if !success {
			slog.Error("No se encontró el dispositivo para marcar como libre", "port", req.Port)
			models.SchedulerMutex.Unlock()
			http.Error(writer, "Dispositivo no encontrado", http.StatusInternalServerError)
			return
		}

		slog.Debug("Finalización de IO recibida", "pid", pidThatFinished, "device", req.Name)

		var processMovedToReady bool
		if ok, moved, errMsg := services.UnblockSyscallBlocked(uint(pidThatFinished)); !ok {
			slog.Error("No se pudo desbloquear el proceso que terminó la IO", "pid", pidThatFinished, "error", errMsg)
		} else {
			processMovedToReady = moved
		}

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

		switch pcb.EstadoActual {
		case models.EstadoBlocked:
			slog.Info("Iniciando E/S para el siguiente proceso en espera (estado BLOCKED)", "pid", nextPid, "device", req.Name)
			deviceToUse, deviceIndex, deviceFound := models.ConnectedDeviceList.Find(func(d ioModels.Device) bool {
				return d.Name == req.Name && d.IsFree
			})

			if !deviceFound {
				slog.Error("No se encontró un dispositivo libre, aunque debería haber uno.", "device_name", req.Name)
			} else {
				deviceToUse.IsFree = false
				deviceToUse.PID = uint(nextPid)
				models.ConnectedDeviceList.Set(deviceIndex, deviceToUse)
				sleepTime, err := strconv.Atoi(pcb.LastSyscallParams[1])
				if err != nil {
					services.EndProcess(pcb, "Error en parámetros de IO")
				} else {
					go services.DispatchIORequest(uint(nextPid), sleepTime, deviceToUse)
				}
			}

		case models.EstadoSuspendidoBlocked:
			// El proceso está suspendido, pero ahora le toca usar la E/S.
			// Se le envía la orden de E/S y se mantiene en SUSPEND_BLOCKED.
			// Solo pasará a SUSPEND_READY cuando esta E/S termine.
			slog.Info("Iniciando E/S para el siguiente proceso en espera (estado SUSPEND_BLOCKED)", "pid", nextPid, "device", req.Name)
			deviceToUse, deviceIndex, deviceFound := models.ConnectedDeviceList.Find(func(d ioModels.Device) bool {
				return d.Name == req.Name && d.IsFree
			})

			if !deviceFound {
				slog.Error("No se encontró un dispositivo libre para proceso suspendido.", "device_name", req.Name)
			} else {
				deviceToUse.IsFree = false
				deviceToUse.PID = uint(nextPid)
				models.ConnectedDeviceList.Set(deviceIndex, deviceToUse)
				sleepTime, err := strconv.Atoi(pcb.LastSyscallParams[1])
				if err != nil {
					services.EndProcess(pcb, "Error en parámetros de IO de proceso suspendido")
				} else {
					// Despachamos la solicitud de E/S. El proceso sigue en SUSPEND_BLOCKED.
					go services.DispatchIORequest(uint(nextPid), sleepTime, deviceToUse)
				}
			}

		default:
			slog.Error("Proceso en espera de IO en estado inesperado. Finalizando.", "pid", pcb.PID, "estado", pcb.EstadoActual)
			services.EndProcess(pcb, "Estado inesperado en cola de espera de IO")
		}

		models.SchedulerMutex.Unlock()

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
