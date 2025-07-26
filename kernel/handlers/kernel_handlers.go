package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"

	cpuModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
	//"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func ConnectIoHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		models.SchedulerMutex.Lock()
		defer models.SchedulerMutex.Unlock()

		var device ioModel.Device
		err := json.NewDecoder(request.Body).Decode(&device)

		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		device.IsFree = true

		slog.Info(fmt.Sprintf("Dispositivo conectado: %v", device))

		// 1.Guarda el dispositivo en el map de dispositivos conectados
		models.ConnectedDeviceList.Add(device)

		// 2.Busca si hay un proceso esperando por este tipo de dispositivo.
		nextPid, found := helpers.GetAndRemoveOnePidForDevice(device.Name)
		if found {
			slog.Info("Nuevo dispositivo conectado y se encontró un proceso en espera. Iniciando E/S.", "pid", nextPid, "device", device.Name)

			// 3. Obtener el PCB del proceso para saber qué E/S necesita.
			pcb, _, pcbFound := services.FindPCBInAnyQueue(uint(nextPid))
			if !pcbFound {
				slog.Error("No se pudo encontrar el PCB del proceso en espera", "pid", nextPid)
				// Opcional: podrías devolver el PID a la cola de espera aquí.
				return
			}

			// 4. Buscar la instancia del dispositivo que acabamos de conectar (sabemos que está libre).
			deviceToUse, deviceIndex, deviceFound := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
				// Comparamos por puerto para asegurarnos de que es el que acaba de conectar.
				return d.Port == device.Port && d.IsFree
			})

			if !deviceFound {
				slog.Error("No se encontró el dispositivo recién conectado, algo anda muy mal.", "port", device.Port)
				return
			}

			// 5. Marcar el dispositivo como ocupado y asignarle el nuevo PID.
			deviceToUse.IsFree = false
			deviceToUse.PID = uint(nextPid)
			err := models.ConnectedDeviceList.Set(deviceIndex, deviceToUse)
			if err != nil {
				slog.Error("Error al actualizar el estado del dispositivo", "error", err)
				return
			}

			// 6. Iniciar la operación de E/S.
			sleepTime, err := strconv.Atoi(pcb.LastSyscallParams[1])
			if err != nil {
				slog.Error("Error al convertir el tiempo de sleep para el proceso en espera", "pid", nextPid, "error", err)
				services.EndProcess(pcb, "Error en parámetros de IO")
				return
			}

			// Se usa una función existente o una nueva que encapsule esta lógica
			// similar a como se hace en FinishExecIOHandler. Por ejemplo:
			go services.DispatchIORequest(uint(nextPid), sleepTime, deviceToUse)
		}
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
		models.SchedulerMutex.Lock()
		defer models.SchedulerMutex.Unlock()

		slog.Warn("¡HANDLER 'FinishDeviceHandler' ACTIVADO POR UNA PETICIÓN!")
		var req ioModel.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		// Asegurarnos de que la razón sea la desconexión
		if req.Reason != "KILL" {
			writer.WriteHeader(http.StatusOK)
			return
		}

		slog.Warn("Señal de desconexión recibida del dispositivo.", "device_name", req.Name, "port", req.Port)

		// 1. Buscar el dispositivo para saber qué PID lo estaba usando ANTES de eliminarlo.
		device, _, found := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
			return d.Port == req.Port
		})

		if found && !device.IsFree {
			// 2. Si un proceso estaba usando el dispositivo, moverlo a EXIT.
			slog.Info("Finalizando proceso que estaba usando el dispositivo desconectado", "pid", device.PID)
			services.MoveProcessToState(device.PID, models.EstadoExit, false)
		}

		// 3. Remover el dispositivo de la lista de conectados.
		models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
			return d.Port == req.Port
		})

		// 4. Verificar si quedan otras instancias de este dispositivo.
		remainingDevices := models.ConnectedDeviceList.FindAll(func(d ioModel.Device) bool {
			return d.Name == req.Name
		})

		// 5. Si era el último, finalizar a TODOS los procesos que lo esperaban.
		if remainingDevices.Size() == 0 {
			slog.Warn("Era la última instancia del dispositivo. Finalizando todos los procesos en espera...", "device_name", req.Name)

			waitingPids, pidsFound := helpers.GetPidsForDevice(req.Name)
			if pidsFound {
				for _, pid := range waitingPids {
					slog.Info("Finalizando proceso huérfano en espera", "pid", pid)
					services.MoveProcessToState(uint(pid), models.EstadoExit, false)
				}
				// Limpiamos la lista de espera para este dispositivo.
				helpers.RemoveDeviceFromWaiting(req.Name)
			}
		}
		// ... (lógica para remover dispositivo y finalizar PCBs) ...
		if req.Reason == "KILL" {
			services.StartLongTermScheduler()
		}
		writer.WriteHeader(http.StatusOK)
	}
}
