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
		models.ConnectedDeviceList.Add(device)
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
		// La respuesta debe ser del tipo que entiende el exterior (cpu/models)
		var cpusParaRespuesta []cpuModel.CpuN

		// Iteramos sobre el mapa del Kernel que usa el tipo interno (kernel/models)
		for _, cpuInterna := range models.ConnectedCpuMap.M {
			// Convertimos del tipo interno al tipo de respuesta
			cpuExterna := cpuModel.CpuN{
				Id:           cpuInterna.Id,
				Ip:           cpuInterna.Ip,
				Port:         cpuInterna.Port,
				IsFree:       cpuInterna.IsFree,
				PIDExecuting: cpuInterna.PIDExecuting,
			}
			cpusParaRespuesta = append(cpusParaRespuesta, cpuExterna)
			slog.Debug(fmt.Sprintf("CPU: %v", cpuInterna))
		}

		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode(cpusParaRespuesta); err != nil {
			slog.Error("No se pudo codificar la lista de CPUs", "error", err)
			http.Error(writer, "Error interno", http.StatusInternalServerError)
		}
	}
}

func FinishDeviceHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var device ioModel.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&device); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		if device.Reason != "KILL" {
			http.Error(writer, "Motivo de finalización no válido", http.StatusBadRequest)
			return
		}

		slog.Info("Se desconecta un dispositivo de I/O", "device", device.Name, "port", device.Port)

		if device.Pid != 10000000 {
			services.EndProcess(device.Pid, fmt.Sprintf("Dispositivo %s desconectado.", device.Name))
		}

		models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
			return d.Port == device.Port
		})

		_, _, otherExists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
			return d.Name == device.Name
		})

		if !otherExists {
			slog.Warn("No quedan más dispositivos del tipo, finalizando procesos en espera", "device", device.Name)
			pidsWaiting, _ := helpers.GetPidsForDevice(device.Name)
			for _, pid := range pidsWaiting {
				services.EndProcess(uint(pid), fmt.Sprintf("Todos los dispositivos %s se desconectaron.", device.Name))
			}
			helpers.RemoveDeviceFromWaiting(device.Name)
		}

		server.SendJsonResponse(writer, device)
	}
}
