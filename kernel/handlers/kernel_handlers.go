package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	cpuModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func ConnectIoHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var device ioModel.Device
		err := json.NewDecoder(request.Body).Decode(&device)

		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		device.IsFree = true

		slog.Debug(fmt.Sprintf("Dispositivo conectado: %v", device))

		// Guarda el dispositivo en la lista de dispositivos conectados
		models.ConnectedDeviceList.Add(device)

		// Al conectarse un nuevo dispositivo, verificamos si hay algún proceso esperando para usarlo
		ProcessNextWaitingDevice(device.Name, writer)

		writer.WriteHeader(http.StatusOK)
	}
}

func ExecuteSyscallHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var syscallRequest models.SyscallRequest
		err := json.NewDecoder(request.Body).Decode(&syscallRequest)
		slog.Debug(fmt.Sprintf("BODY: %v", syscallRequest))
		if err != nil {
			http.Error(writer, "Error al decodificar el cuerpo de la solicitud", http.StatusBadRequest)
			return
		}

		services.ExecuteSyscall(syscallRequest, writer)
	}
}

func GetDevicesMapHandlers() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		models.ConnectedDeviceList.ForEach(func(device ioModel.Device) {
			slog.Debug(fmt.Sprintf("Device: %v", device))
		})
		writer.WriteHeader(http.StatusOK)
	}
}

func GetCpuMapHandlers() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var cpus []cpuModel.CpuN

		for _, cpu := range models.ConnectedCpuMap.M {
			cpus = append(cpus, *cpu)
			slog.Debug(fmt.Sprintf("CPU: %v", cpu))
		}

		writer.Header().Set("Content-Type", "application/json")
		err := json.NewEncoder(writer).Encode(cpus)
		if err != nil {
			slog.Error("No se pudo codificar la lista de CPUs", "error", err)
			http.Error(writer, "Error interno", http.StatusInternalServerError)
			return
		}
	}
}

func FinishDeviceHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var device ioModel.DeviceResponse
		err := json.NewDecoder(request.Body).Decode(&device)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		if device.Reason != "KILL" {
			slog.Warn("Se recibió una finalización de dispositivo sin motivo KILL", "device", device.Name)
			http.Error(writer, "Motivo de finalización no válido", http.StatusBadRequest)
			return
		}

		slog.Info("Se desconecta un dispositivo de I/O", "device", device.Name, "port", device.Port)

		// 1. Finalizar el proceso que estaba corriendo en esa IO (si lo había)
		// El PID inválido indica que no había proceso en ejecución
		if device.Pid != 10000000 {
			services.EndProcess(device.Pid, fmt.Sprintf("Dispositivo %s desconectado durante su ejecución.", device.Name))
		}

		// 2. Eliminar el dispositivo de la lista de conectados
		models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
			return d.Port == device.Port
		})

		// 3. Verificar si quedan otros dispositivos del mismo tipo
		_, _, otherExists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
			return d.Name == device.Name
		})

		// 4. Si no quedan más, finalizar todos los procesos en la cola de espera.
		if !otherExists {
			slog.Warn("No quedan más dispositivos del tipo, finalizando procesos en espera", "device", device.Name)

			models.QueuesMutex.Lock()
			pidsWaiting, _ := helpers.GetPidsForDevice(device.Name)
			models.QueuesMutex.Unlock()

			for _, pid := range pidsWaiting {
				services.EndProcess(uint(pid), fmt.Sprintf("Todos los dispositivos %s se desconectaron.", device.Name))
			}
			// Limpiar la cola de espera para ese dispositivo
			models.QueuesMutex.Lock()
			helpers.RemoveDeviceFromWaiting(device.Name)
			models.QueuesMutex.Unlock()
		}

		server.SendJsonResponse(writer, device)
	}
}
