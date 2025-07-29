package services

import (
	"fmt"
	"log/slog"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// ExecuteIO ahora retorna un bool: true si el proceso debe finalizar.
func ExecuteIO(pcb *models.PCB, syscallRequest models.SyscallRequest) bool {
	pcb.LastSyscallParams = syscallRequest.Values
	deviceName := syscallRequest.Values[0]

	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name
	})

	if !exists {
		slog.Error(fmt.Sprintf("Dispositivo de IO '%s' no encontrado. Proceso será finalizado.", deviceName), "PID", pcb.PID)
		// No llamamos a EndProcess aquí. Solo retornamos true.
		return true // Indicar al llamador que finalice el proceso.
	}

	// Si el dispositivo existe, la lógica continúa como antes.
	models.QueueExec.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })
	models.QueueBlocked.Add(pcb)
	TransitionState(pcb, models.EstadoBlocked)

	slog.Info(fmt.Sprintf("## (%d) - Bloqueado por IO: %s", pcb.PID, deviceName))

	device, deviceIndex, isFree := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name && d.IsFree
	})

	if !isFree {
		slog.Debug(fmt.Sprintf("Dispositivo %s ocupado, PID %d en espera", deviceName, pcb.PID))
		helpers.AddPidForDevice(deviceName, int(pcb.PID))
	} else {
		slog.Debug(fmt.Sprintf("Dispositivo %s libre, asignando a PID %d", deviceName, pcb.PID))
		device.IsFree = false
		device.PID = pcb.PID
		models.ConnectedDeviceList.Set(deviceIndex, device)
		sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
		go DispatchIORequest(pcb.PID, sleepTime, device)
	}

	return false // El proceso no debe finalizar, solo se bloqueó.
}

func ExecuteDUMP(pcb *models.PCB, syscallRequest models.SyscallRequest) {

	// 1. Mover el proceso de EXECUTING a BLOCKED
	models.QueueExec.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })
	models.QueueBlocked.Add(pcb)
	TransitionState(pcb, models.EstadoBlocked)

	// 2. Lanzamos el servicio en una goroutine para no bloquear el kernel
	//    mientras espera la respuesta del módulo Memoria.
	go DumpServices(pcb.PID, pcb.Size)
}
