package services

import (
	"fmt"
	"log/slog"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// func ExecuteIO(pcb *models.PCB, syscallRequest models.SyscallRequest) {
// 	// Parámetros de la syscall
// 	pcb.LastSyscallParams = syscallRequest.Values
// 	deviceName := syscallRequest.Values[0]

// 	// 1. PRIMERO, verificar si el dispositivo existe ANTES de cualquier cambio de estado.
// 	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
// 		return deviceName == d.Name
// 	})

// 	if !exists {
// 		slog.Error(fmt.Sprintf("Dispositivo de IO '%s' no encontrado en el sistema. Finalizando proceso.", deviceName), "PID", pcb.PID)
// 		EndProcess(pcb, fmt.Sprintf("Intento de uso de dispositivo inexistente: %s", deviceName))
// 		return
// 	}

// 	// 2. Mover el proceso de EXECUTING a BLOCKED
// 	models.QueueExec.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })
// 	models.QueueBlocked.Add(pcb)
// 	TransitionState(pcb, models.EstadoBlocked) // Actualizar estado y métricas

// 	slog.Info(fmt.Sprintf("## (%d) - Bloqueado por IO: %s", pcb.PID, deviceName))

// 	// 3. Lógica para asignar dispositivo o poner en espera
// 	// Busca una instancia LIBRE de ese dispositivo.
// 	device, deviceIndex, isFree := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
// 		return deviceName == d.Name && d.IsFree
// 	})

// 	if !isFree {
// 		// No hay dispositivo libre, poner en espera.
// 		slog.Debug(fmt.Sprintf("Dispositivo %s ocupado, PID %d en espera", deviceName, pcb.PID))
// 		helpers.AddPidForDevice(deviceName, int(pcb.PID))
// 		return
// 	}

// 	// Hay un dispositivo libre, asignarlo y despachar.
// 	slog.Debug(fmt.Sprintf("Dispositivo %s libre, asignando a PID %d", deviceName, pcb.PID))
// 	device.IsFree = false
// 	device.PID = pcb.PID
// 	err := models.ConnectedDeviceList.Set(deviceIndex, device)

// 	if err != nil {
// 		slog.Error("Error al marcar el dispositivo como ocupado", "error", err)
// 		// Si falla, revertimos moviendo el proceso a EXIT.
// 		EndProcess(pcb, "Error interno del Kernel al asignar dispositivo")
// 		return
// 	}

// 	sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
// 	go DispatchIORequest(pcb.PID, sleepTime, device)
// }

// Esta función solo se encarga de la lógica de IO, asumiendo que el proceso YA ESTÁ en BLOCKED.
func HandleIODispatch(pcb *models.PCB, syscallRequest models.SyscallRequest) {
	pcb.LastSyscallParams = syscallRequest.Values
	deviceName := syscallRequest.Values[0]

	// 1. Verificar si el dispositivo existe (ya no es necesario cambiar el estado aquí)
	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name
	})
	if !exists {
		slog.Error(fmt.Sprintf("Dispositivo de IO '%s' no encontrado en el sistema. Finalizando proceso.", deviceName), "PID", pcb.PID)
		EndProcess(pcb, fmt.Sprintf("Intento de uso de dispositivo inexistente: %s", deviceName))
		return
	}

	slog.Info(fmt.Sprintf("## (%d) - Bloqueado por IO: %s", pcb.PID, deviceName))

	// 2. Lógica para asignar dispositivo o poner en espera
	device, deviceIndex, isFree := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name && d.IsFree
	})

	if !isFree {
		slog.Debug(fmt.Sprintf("Dispositivo %s ocupado, PID %d en espera", deviceName, pcb.PID))
		helpers.AddPidForDevice(deviceName, int(pcb.PID))
		return
	}

	// 3. El resto de la lógica para despachar la IO...
	slog.Debug(fmt.Sprintf("Dispositivo %s libre, asignando a PID %d", deviceName, pcb.PID))
	device.IsFree = false
	device.PID = pcb.PID
	err := models.ConnectedDeviceList.Set(deviceIndex, device)
	if err != nil {
		slog.Error("Error al marcar el dispositivo como ocupado", "error", err)
		EndProcess(pcb, "Error interno del Kernel al asignar dispositivo")
		return
	}
	sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
	go DispatchIORequest(pcb.PID, sleepTime, device)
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
