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

// endProcessByPID_unsafe es una versión interna para ser usada cuando el lock ya está tomado.
func endProcessByPID_unsafe(pid uint, reason string) {
	pcb, _, found := services.FindPCBInAnyQueue(pid)
	if !found {
		slog.Warn("Se intentó finalizar un proceso que ya no existe.", "pid", pid, "reason", reason)
		return
	}
	// Llama a la versión _unsafe que ya existe en kernel_services.
	services.MoveProcessToState(pcb.PID, models.EstadoExit, false)
}

// handleDeviceDisconnection maneja la lógica de desconexión sin causar deadlocks.
func handleDeviceDisconnection(req ioModel.DeviceResponse) {
	models.SchedulerMutex.Lock()

	// 1. Buscar el dispositivo para saber qué PID lo estaba usando.
	device, _, found := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return d.Port == req.Port
	})

	// 2. Si un proceso lo estaba usando, finalizarlo usando la versión _unsafe.
	if found && !device.IsFree {
		slog.Info(fmt.Sprintf("Finalizando proceso <%d> por desconexión de dispositivo %s", device.PID, device.Name))
		endProcessByPID_unsafe(device.PID, fmt.Sprintf("Dispositivo %s desconectado durante uso", device.Name))
	}

	// 3. Remover el dispositivo de la lista de conectados.
	models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
		return d.Port == req.Port
	})

	// 4. Verificar si quedan otras instancias del dispositivo.
	_, _, remainingInstanceFound := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return d.Name == req.Name
	})

	// 5. Si era el último, finalizar a TODOS los procesos que están en BLOCKED esperando.
	if !remainingInstanceFound {
		slog.Warn("Era la última instancia del dispositivo. Finalizando todos los procesos huérfanos...", "device_name", req.Name)

		waitingPids, pidsFound := helpers.GetPidsForDevice(req.Name)
		if pidsFound {
			for _, pid := range waitingPids {
				slog.Info("Finalizando proceso huérfano en espera", "pid", pid)
				endProcessByPID_unsafe(uint(pid), fmt.Sprintf("Dispositivo %s ya no existe en el sistema", req.Name))
			}
			helpers.RemoveDeviceFromWaiting(req.Name)
		}
	}

	models.SchedulerMutex.Unlock() // LIBERAMOS EL LOCK

	// 6. Notificar al planificador de largo plazo UNA SOLA VEZ al final.
	services.StartLongTermScheduler()
}

// FinishDeviceHandler maneja tanto el fin de I/O como la desconexión, delegando al servicio.
func FinishDeviceHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var req ioModel.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		if req.Reason == "KILL" {
			slog.Warn("Señal de desconexión recibida del dispositivo.", "device_name", req.Name, "port", req.Port)
			// La lógica ahora vive completamente en el servicio.
			services.ProcessDeviceDisconnection(req)
		} else {
			// La finalización de I/O normal sigue igual.
			if err := services.ProcessCompletedIO(req); err != nil {
				http.Error(writer, err.Error(), http.StatusInternalServerError)
				return
			}
		}

		writer.WriteHeader(http.StatusOK)
	}
}
