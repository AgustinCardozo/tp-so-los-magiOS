package services

import (
	"fmt"
	"log/slog"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// ExecuteIO ahora recibe el pcb y la request. Su única misión es despachar la E/S o encolar el proceso.
func ExecuteIO(pcb *models.PCB, syscallRequest models.SyscallRequest) {
	// Guardamos los parámetros de la syscall en el PCB para usarlos si otro proceso termina su E/S.
	pcb.LastSyscallParams = syscallRequest.Values

	deviceName := syscallRequest.Values[0]

	// 1. Busca si el tipo de dispositivo solicitado existe.
	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name
	})

	if !exists {
		slog.Error(fmt.Sprintf("No se encontro al dispositivo %s", deviceName))
		EndProcess(pcb, fmt.Sprintf("Dispositivo de I/O no encontrado: %s", deviceName))
		return
	}

	// 2. Busca una instancia LIBRE de ese dispositivo.
	device, deviceIndex, isFree := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name && d.IsFree
	})

	// 3. Si no hay ninguno libre, lo añade a la lista de espera del dispositivo.
	//    El proceso ya está en BLOCKED, así que no hay que hacer nada más.
	if !isFree {
		slog.Debug(fmt.Sprintf("Dispositivo %s ocupado, PID %d en espera", deviceName, pcb.PID))
		helpers.AddPidForDevice(deviceName, int(pcb.PID))
		return
	}

	// 4. Si hay un dispositivo libre, lo usa.
	slog.Debug(fmt.Sprintf("Dispositivo %s libre, asignando a PID %d", deviceName, pcb.PID))
	device.IsFree = false
	device.PID = pcb.PID
	err := models.ConnectedDeviceList.Set(deviceIndex, device)
	if err != nil {
		slog.Error("Error al marcar el dispositivo como ocupado", "error", err)
		EndProcess(pcb, "Error interno del Kernel")
		return
	}

	sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
	go DispatchIORequest(pcb.PID, sleepTime, device)
}

func ExecuteDUMP(pcb *models.PCB, syscallRequest models.SyscallRequest) {
	// El proceso ya fue movido a BLOCKED por el planificador.
	// Simplemente llamamos a DumpServices.
	DumpServices(pcb.PID, pcb.Size)
}
