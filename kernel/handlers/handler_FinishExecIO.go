package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"

	ioModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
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
			slog.Error("Error al quitar el dispositivo. Qué rompimos? :(")
			http.Error(writer, "Error al quitar el dispositivo. Qué rompimos? :(", http.StatusBadRequest)
			return
		}

		slog.Debug("Solicitud de finalización de IO recibida", "pid", pid)
		slog.Debug(fmt.Sprintf("Motivo de desalojo: %s", req.Reason))

		//chequeo si hay un otro proceso esperando por el dispostivo
		go ProcessNextWaitingDevice(req, writer)

		isSuccess, errorMessage := services.UnblockSyscallBlocked(uint(pid))

		if !isSuccess {
			slog.Error(errorMessage)
			http.Error(writer, errorMessage, http.StatusBadRequest)
			return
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

	// Recuperar la info de IO pendiente
	deviceName := pcb.IODeviceName
	sleepTime := pcb.IOSleepTime

	// Buscar el device en la lista de dispositivos conectados
	device, _, found := models.ConnectedDeviceList.Find(func(d ioModels.Device) bool {
		return d.Name == deviceName
	})
	if !found {
		slog.Error(fmt.Sprintf("No se encontró el dispositivo <%s> para el proceso <%d>", deviceName, pcb.PID))
		return
	}

	// Asignar el dispositivo al proceso (IsFree=false, PID=pcb.PID)
	device.IsFree = false
	device.PID = pcb.PID
	// Actualizar el device en la lista
	idx := -1
	for i := 0; i < models.ConnectedDeviceList.Size(); i++ {
		d, _ := models.ConnectedDeviceList.Get(i)
		if d.Name == device.Name && d.Port == device.Port {
			idx = i
			break
		}
	}
	if idx != -1 {
		models.ConnectedDeviceList.Set(idx, device)
	}
	// Ejecutar la IO
	err := services.SleepDevice(pcb.PID, sleepTime, device)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al ejecutar IO para el proceso <%d>: %v", pcb.PID, err))
		return
	}

	// Limpiar la info de IO pendiente
	pcb.IODeviceName = ""
	pcb.IOSleepTime = 0
}
