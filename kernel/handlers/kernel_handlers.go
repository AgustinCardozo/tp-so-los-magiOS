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
		var device ioModel.Device
		if err := json.NewDecoder(request.Body).Decode(&device); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		models.SchedulerMutex.Lock()

		device.IsFree = true
		slog.Info(fmt.Sprintf("Dispositivo conectado: %v", device))
		models.ConnectedDeviceList.Add(device)

		nextPid, found := helpers.GetAndRemoveOnePidForDevice(device.Name)
		if !found {
			// No hay procesos esperando, simplemente terminamos.
			models.SchedulerMutex.Unlock()
			writer.WriteHeader(http.StatusOK)
			return
		}

		// --- SECCIÓN CRÍTICA DE CORRECCIÓN ---
		slog.Info("Nuevo dispositivo conectado y se encontró un proceso en espera. Iniciando E/S.", "pid", nextPid, "device", device.Name)
		pcb, _, pcbFound := services.FindPCBInAnyQueue(uint(nextPid))

		if !pcbFound {
			slog.Error("No se pudo encontrar el PCB del proceso en espera", "pid", nextPid)
			models.SchedulerMutex.Unlock()
			writer.WriteHeader(http.StatusOK)
			return
		}

		// AGREGADO: Se asegura que el proceso esté en BLOCKED antes de usar la IO.
		if pcb.EstadoActual != models.EstadoBlocked {
			slog.Warn("Proceso en espera de IO no estaba en BLOCKED. Corrigiendo estado.", "pid", pcb.PID, "estado_actual", pcb.EstadoActual)
			services.MoveProcessToState(pcb.PID, models.EstadoBlocked, false)
		}
		// --- FIN DE SECCIÓN CRÍTICA DE CORRECCIÓN ---

		// Re-buscamos el dispositivo recién agregado para asignarle el PID
		deviceToUse, deviceIndex, _ := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
			return d.Port == device.Port
		})

		deviceToUse.IsFree = false
		deviceToUse.PID = uint(nextPid)
		if err := models.ConnectedDeviceList.Set(deviceIndex, deviceToUse); err != nil {
			slog.Error("Error al actualizar el estado del dispositivo", "error", err)
			models.SchedulerMutex.Unlock()
			writer.WriteHeader(http.StatusOK)
			return
		}

		sleepTime, err := strconv.Atoi(pcb.LastSyscallParams[1])
		if err != nil {
			services.EndProcess(pcb, "Error en parámetros de IO")
			models.SchedulerMutex.Unlock()
			writer.WriteHeader(http.StatusOK)
			return
		}

		models.SchedulerMutex.Unlock()

		go services.DispatchIORequest(uint(nextPid), sleepTime, deviceToUse)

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

// FinishDeviceHandler maneja la desconexión notificada de un dispositivo de I/O.
func FinishDeviceHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var req ioModel.DeviceResponse
		if err := json.NewDecoder(request.Body).Decode(&req); err != nil {
			slog.Error("Error decodificando el cuerpo en FinishDeviceHandler", "error", err)
			http.Error(writer, "Request inválida", http.StatusBadRequest)
			return
		}

		slog.Debug("Recibida notificación de dispositivo", "name", req.Name, "port", req.Port, "reason", req.Reason)

		if req.Reason != "KILL" {
			writer.WriteHeader(http.StatusOK)
			return
		}

		slog.Warn("Señal de desconexión 'KILL' recibida. Respondiendo OK y procesando en segundo plano...", "device_name", req.Name, "port", req.Port)

		// 1. Responde INMEDIATAMENTE al módulo de I/O para liberarlo.
		writer.WriteHeader(http.StatusOK)

		// 2. Lanza TODA la lógica de limpieza en una nueva goroutine.
		go func() {
			models.SchedulerMutex.Lock()
			defer models.SchedulerMutex.Unlock()

			device, _, found := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
				return d.Port == req.Port
			})

			if found && !device.IsFree {
				slog.Warn("El dispositivo estaba en uso. Finalizando proceso.", "pid", device.PID)
				services.EndProcessByPID_unsafe(device.PID, fmt.Sprintf("Dispositivo %s desconectado durante uso", device.Name))
			}

			models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
				return d.Port == req.Port
			})

			_, _, remainingInstanceFound := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
				return d.Name == req.Name
			})

			if !remainingInstanceFound {
				slog.Warn("Era la última instancia del dispositivo. Finalizando todos los procesos huérfanos...", "device_name", req.Name)

				// 1. Finalizar procesos en la lista de espera.
				if waitingPids, pidsFound := helpers.GetPidsForDevice(req.Name); pidsFound {
					for _, pid := range waitingPids {
						services.EndProcessByPID_unsafe(uint(pid), fmt.Sprintf("Dispositivo %s ya no existe en el sistema", req.Name))
					}
					helpers.RemoveDeviceFromWaiting(req.Name)
				}

				// 2. (ESTA ES LA PARTE NUEVA Y CRUCIAL)
				// Finalizar procesos que quedaron "en curso" en la cola BLOCKED.
				processesToKill := models.QueueBlocked.FindAll(func(pcb *models.PCB) bool {
					// Verifica que el proceso esté bloqueado por una syscall de IO y que el nombre del dispositivo coincida.
					return len(pcb.LastSyscallParams) > 0 && pcb.LastSyscallParams[0] == req.Name
				})

				if processesToKill.Size() > 0 {
					slog.Warn("Encontrados procesos huérfanos en BLOCKED. Finalizando...", "count", processesToKill.Size())
					processesToKill.ForEach(func(pcb *models.PCB) {
						services.EndProcessByPID_unsafe(pcb.PID, fmt.Sprintf("Dispositivo %s desconectado mientras el proceso estaba bloqueado", req.Name))
					})
				}
			}

			services.StartLongTermScheduler()
		}()
	}
}
