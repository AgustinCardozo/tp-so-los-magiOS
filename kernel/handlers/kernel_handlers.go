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
)

func ConnectIoHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var device ioModel.Device
		if err := json.NewDecoder(request.Body).Decode(&device); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		// El handler solo delega el trabajo al servicio.
		if err := services.ProcessNewDeviceConnection(device); err != nil {
			http.Error(writer, err.Error(), http.StatusInternalServerError)
			return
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

		var req ioModel.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		if req.Reason != "KILL" {
			writer.WriteHeader(http.StatusOK)
			return
		}

		slog.Warn("Señal de desconexión recibida del dispositivo.", "device_name", req.Name, "port", req.Port)

		// 1. Buscar el dispositivo para saber qué PID lo estaba usando.
		device, _, found := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
			return d.Port == req.Port
		})

		// 2. Si un proceso lo estaba usando, finalizarlo usando el servicio EndProcess.
		if found && !device.IsFree {
			services.EndProcessByPID(device.PID, fmt.Sprintf("Dispositivo %s desconectado durante uso", device.Name))
		}

		// 3. Remover el dispositivo de la lista de conectados.
		models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
			return d.Port == req.Port
		})

		// 4. Verificar si quedan otras instancias del dispositivo.
		_, _, remainingInstanceFound := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
			return d.Name == req.Name
		})

		// 5. Si era el último, finalizar SÓLO a los procesos que están en BLOCKED esperando.
		if !remainingInstanceFound {
			slog.Warn("Era la última instancia del dispositivo. Finalizando todos los procesos huérfanos...", "device_name", req.Name)

			waitingPids, pidsFound := helpers.GetPidsForDevice(req.Name)
			if pidsFound {
				for _, pid := range waitingPids {
					slog.Info("Finalizando proceso huérfano en espera", "pid", pid)
					services.EndProcessByPID(uint(pid), fmt.Sprintf("Dispositivo %s ya no existe en el sistema", req.Name))
				}
				// Limpiamos la lista de espera DESPUÉS de haber procesado a todos los PIDs.
				helpers.RemoveDeviceFromWaiting(req.Name)
			}
		}

		// 6. Notificar al planificador de largo plazo para que procese las finalizaciones.
		services.StartLongTermScheduler()
		writer.WriteHeader(http.StatusOK)
	}
}
