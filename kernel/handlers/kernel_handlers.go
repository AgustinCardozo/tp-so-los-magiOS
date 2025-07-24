package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"

	cpuModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
	//"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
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

		slog.Info(fmt.Sprintf("Dispositivo conectado: %v", device))

		//Guarda el dispositivo en el map de dispositivos conectados
		models.ConnectedDeviceList.Add(device)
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
		//writer.WriteHeader(http.StatusOK)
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
		slog.Warn("¡HANDLER 'FinishDeviceHandler' ACTIVADO POR UNA PETICIÓN!")
		var req ioModel.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		// Verificamos que la razón sea la desconexión del dispositivo
		if req.Reason == "KILL" {
			slog.Warn("Señal de desconexión recibida del dispositivo.", "device_name", req.Name, "port", req.Port)

			// 1. Remover el dispositivo de la lista de conectados.
			models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
				return d.Port == req.Port
			})

			// 2. Verificar si quedan otras instancias de este dispositivo.
			remainingDevices := models.ConnectedDeviceList.FindAll(func(d ioModel.Device) bool {
				return d.Name == req.Name
			})

			// 3. Si era el último, finalizar todos los procesos que lo esperaban.
			if remainingDevices.Size() == 0 {
				slog.Warn("Era la última instancia del dispositivo. Finalizando procesos en espera...", "device_name", req.Name)

				waitingPids, found := helpers.GetPidsForDevice(req.Name)
				if found {
					for _, pid := range waitingPids {
						// Buscamos el PCB en cualquier cola (BLOCKED o SUSP_BLOCKED).
						pcb, _, pcbFound := services.FindPCBInAnyQueue(uint(pid))
						if pcbFound && (pcb.EstadoActual == models.EstadoBlocked || pcb.EstadoActual == models.EstadoSuspendidoBlocked) {
							slog.Info("Finalizando proceso huérfano", "pid", pid, "estado_actual", pcb.EstadoActual)
							// Movemos el proceso directamente a EXIT.
							services.MoveProcessToState(uint(pid), models.EstadoExit, false)
						}
					}
					// Limpiamos la lista de espera para este dispositivo.
					helpers.RemoveDeviceFromWaiting(req.Name)
				}
			}
		}

		writer.WriteHeader(http.StatusOK)
	}
}
