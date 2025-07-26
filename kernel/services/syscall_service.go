package services

import (
	"fmt"
	"log/slog"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

func ExecuteIO(pcb *models.PCB, syscallRequest models.SyscallRequest) {
	// Adquirimos el bloqueo para toda la operación atómica
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()

	// 1. Mover el proceso de EXECUTING a BLOCKED
	models.QueueExec.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })
	models.QueueBlocked.Add(pcb)
	TransitionState(pcb, models.EstadoBlocked) // Actualizar estado y métricas

	// 2. Lógica para asignar dispositivo o poner en espera
	pcb.LastSyscallParams = syscallRequest.Values
	deviceName := syscallRequest.Values[0]

	// Primero, verifica que un dispositivo con ese nombre exista en el sistema.
	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name
	})
	if !exists {
		slog.Error(fmt.Sprintf("No se encontro al dispositivo %s", deviceName))

		// 1. Ya que lo movimos a BLOCKED, lo sacamos de ahí para pasarlo a EXIT.
		models.QueueBlocked.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })

		// 2. Lo añadimos a la cola de finalizados.
		models.QueueExit.Add(pcb)
		TransitionState(pcb, models.EstadoExit)

		// 3. Notificamos al planificador de largo plazo para que procese la finalización.
		StartLongTermScheduler()
		return
	}
	// Ahora, busca una instancia LIBRE de ese dispositivo.
	device, deviceIndex, isFree := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return deviceName == d.Name && d.IsFree
	})

	if !isFree {
		// No hay dispositivo libre, poner en espera.
		slog.Debug(fmt.Sprintf("Dispositivo %s ocupado, PID %d en espera", deviceName, pcb.PID))
		helpers.AddPidForDevice(deviceName, int(pcb.PID))
		return
	}

	// Hay un dispositivo libre, asignarlo y despachar.
	slog.Debug(fmt.Sprintf("Dispositivo %s libre, asignando a PID %d", deviceName, pcb.PID))
	device.IsFree = false
	device.PID = pcb.PID
	err := models.ConnectedDeviceList.Set(deviceIndex, device)

	// ----> CÓDIGO CORREGIDO <----
	if err != nil {
		slog.Error("Error al marcar el dispositivo como ocupado", "error", err)
		EndProcess(pcb, "Error interno del Kernel")
		return
	}
	// ----> FIN DE CORRECCIÓN <----

	sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
	go DispatchIORequest(pcb.PID, sleepTime, device)
}

func ExecuteDUMP(pcb *models.PCB, syscallRequest models.SyscallRequest) {
	// Adquirimos el bloqueo para la operación atómica
	models.SchedulerMutex.Lock()

	// 1. Mover el proceso de EXECUTING a BLOCKED
	models.QueueExec.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })
	models.QueueBlocked.Add(pcb)
	TransitionState(pcb, models.EstadoBlocked)

	// Liberamos el bloqueo ANTES de la operación de larga duración
	models.SchedulerMutex.Unlock()

	// 2. Lanzamos el servicio en una goroutine para no bloquear el kernel
	//    mientras espera la respuesta del módulo Memoria.
	go DumpServices(pcb.PID, pcb.Size)
}
