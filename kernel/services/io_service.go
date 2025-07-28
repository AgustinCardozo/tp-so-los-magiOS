package services

import (
	"fmt"
	"log/slog"
	"strconv"

	ioModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// ProcessCompletedIO maneja toda la lógica de cuando una I/O finaliza.
func ProcessCompletedIO(req ioModels.DeviceResponse) error {
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()

	// 1. Libera el dispositivo y obtiene el PID del proceso que terminó.
	success, pidThatFinished := FinishDevice(req.Port)
	if !success {
		msg := fmt.Sprintf("No se encontró el dispositivo para marcar como libre, puerto: %d", req.Port)
		slog.Error(msg)
		return fmt.Errorf(msg)
	}
	slog.Debug("Finalización de IO recibida", "pid", pidThatFinished, "device", req.Name)

	// 2. Mueve el proceso que terminó su I/O de BLOCKED a READY.
	if success, errMsg := UnblockSyscallBlocked(uint(pidThatFinished)); !success {
		slog.Error("No se pudo desbloquear el proceso que terminó la IO", "pid", pidThatFinished, "error", errMsg)
	}

	// 3. Busca si hay otro proceso esperando por este tipo de dispositivo.
	slog.Debug("Buscando próximo proceso en espera para el dispositivo", "device_name", req.Name)
	nextPid, found := helpers.GetAndRemoveOnePidForDevice(req.Name)

	if found {
		slog.Info("Iniciando E/S para el siguiente proceso en espera", "pid", nextPid, "device", req.Name)

		// A. Obtener el PCB del proceso para saber qué E/S necesita.
		pcb, _, pcbFound := findPCBInAnyQueue_unsafe(uint(nextPid))
		if !pcbFound {
			slog.Error("No se pudo encontrar el PCB del proceso en espera", "pid", nextPid)
			return nil
		}

		// B. Buscar el dispositivo que se liberó para volver a usarlo.
		deviceToUse, deviceIndex, deviceFound := models.ConnectedDeviceList.Find(func(d ioModels.Device) bool {
			return d.Name == req.Name && d.IsFree
		})
		if !deviceFound {
			slog.Error("No se encontró un dispositivo libre para el siguiente proceso, aunque debería haber uno.", "device_name", req.Name)
			return nil
		}

		// C. Marcar el dispositivo como ocupado y asignarle el nuevo PID.
		deviceToUse.IsFree = false
		deviceToUse.PID = uint(nextPid)
		if err := models.ConnectedDeviceList.Set(deviceIndex, deviceToUse); err != nil {
			slog.Error("error al actualizar el estado del dispositivo", "error", err)
			return err
		}

		// D. Iniciar la operación de E/S.
		sleepTime, err := strconv.Atoi(pcb.LastSyscallParams[1])
		if err != nil {
			slog.Error("Error al convertir el tiempo de sleep para el siguiente proceso en IO", "pid", nextPid, "error", err)
			EndProcess(pcb, "Error en parámetros de IO")
			return nil
		}
		go DispatchIORequest(uint(nextPid), sleepTime, deviceToUse)

	} else {
		slog.Debug("No hay más procesos esperando por este dispositivo.", "device_name", req.Name)
	}
	return nil
}

// ProcessNewDeviceConnection maneja la lógica de cuando un nuevo dispositivo de I/O se conecta.
func ProcessNewDeviceConnection(device ioModels.Device) error {
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()

	device.IsFree = true
	slog.Info(fmt.Sprintf("Dispositivo conectado: %v", device))

	// 1. Guarda el dispositivo en la lista de dispositivos conectados.
	models.ConnectedDeviceList.Add(device)

	// 2. Busca si hay un proceso esperando por este tipo de dispositivo.
	nextPid, found := helpers.GetAndRemoveOnePidForDevice(device.Name)
	if found {
		slog.Info("Nuevo dispositivo conectado y se encontró un proceso en espera. Iniciando E/S.", "pid", nextPid, "device", device.Name)

		// 3. Obtener el PCB del proceso.
		pcb, _, pcbFound := findPCBInAnyQueue_unsafe(uint(nextPid))
		if !pcbFound {
			slog.Error("No se pudo encontrar el PCB del proceso en espera", "pid", nextPid)
			return nil
		}

		// 4. Buscar la instancia del dispositivo que acabamos de conectar.
		deviceToUse, deviceIndex, deviceFound := models.ConnectedDeviceList.Find(func(d ioModels.Device) bool {
			return d.Port == device.Port && d.IsFree
		})
		if !deviceFound {
			slog.Error("No se encontró el dispositivo recién conectado, algo anda muy mal.", "port", device.Port)
			return nil
		}

		// 5. Marcar el dispositivo como ocupado.
		deviceToUse.IsFree = false
		deviceToUse.PID = uint(nextPid)
		if err := models.ConnectedDeviceList.Set(deviceIndex, deviceToUse); err != nil {
			slog.Error("Error al actualizar el estado del dispositivo", "error", err)
			return err
		}

		// 6. Iniciar la operación de E/S.
		sleepTime, err := strconv.Atoi(pcb.LastSyscallParams[1])
		if err != nil {
			slog.Error("Error al convertir el tiempo de sleep para el proceso en espera", "pid", nextPid, "error", err)
			EndProcess(pcb, "Error en parámetros de IO")
			return nil
		}
		go DispatchIORequest(uint(nextPid), sleepTime, deviceToUse)
	}
	return nil
}
