package services

import (
	"fmt"
	"log/slog"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

func ExecuteIO(result models.PCBExecuteRequest) {
	// Obtenemos los parámetros de la syscall de I/O
	deviceName := result.SyscallRequest.Values[0]
	pid := result.SyscallRequest.Pid

	// 1. Verificamos que un dispositivo con ese nombre esté conectado al sistema.
	_, _, deviceExists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return d.Name == deviceName
	})

	if !deviceExists {
		slog.Error(fmt.Sprintf("Dispositivo '%s' no encontrado. Finalizando proceso.", deviceName), "pid", pid)
		// El proceso ya está en BLOCKED, lo movemos a EXIT porque la syscall es imposible.
		MoveProcessToState(pid, models.EstadoExit, false)
		return
	}

	// 2. Agregamos el PID a una cola de espera lógica para ese tipo de dispositivo.
	helpers.AddPidForDevice(deviceName, int(pid))

	// 3. Buscamos una instancia FÍSICA de ese dispositivo que esté LIBRE.
	var freeDevice ioModel.Device
	var freeDeviceIndex int = -1
	var foundFreeDevice bool = false

	for i := 0; i < models.ConnectedDeviceList.Size(); i++ {
		dev, _ := models.ConnectedDeviceList.Get(i)
		if dev.Name == deviceName && dev.IsFree {
			freeDevice = dev // <-- ESTA ES LA LÍNEA CORREGIDA
			freeDeviceIndex = i
			foundFreeDevice = true
			break
		}
	}

	// 4. Si NO hay dispositivos libres, el trabajo aquí termina.
	if !foundFreeDevice {
		slog.Info(fmt.Sprintf("## Dispositivo '%s' ocupado. PID <%d> queda en espera en la cola BLOCKED.", deviceName, pid))
		// No hacemos nada más. El proceso ya está bloqueado y en la cola de espera lógica.
		// La lógica en `FinishExecIOHandler` se encargará de despertarlo cuando un dispositivo se libere.
		return
	}

	// 5. Si encontramos un dispositivo libre, lo asignamos y lo usamos.
	slog.Info(fmt.Sprintf("## PID <%d> asignado al dispositivo '%s' (instancia en puerto %d).", pid, deviceName, freeDevice.Port))

	// Marcamos la instancia específica del dispositivo como ocupada.
	freeDevice.IsFree = false
	freeDevice.PID = pid
	err := models.ConnectedDeviceList.Set(freeDeviceIndex, freeDevice)
	if err != nil {
		slog.Error("Error crítico al marcar el dispositivo como ocupado. Abortando I/O.", "err", err)
		helpers.RemoveSpecificPidFromDevice(deviceName, int(pid))
		MoveProcessToState(pid, models.EstadoExit, false)
		return
	}

	// 6. Nos comunicamos con el dispositivo.
	deviceForRequest := ioModel.Device{Ip: freeDevice.Ip, Port: freeDevice.Port, Name: deviceName}
	sleepTime, _ := strconv.Atoi(result.SyscallRequest.Values[1])

	err = SleepDevice(pid, sleepTime, deviceForRequest)
	if err != nil {
		slog.Error("Falló la comunicación con el dispositivo de I/O.", "err", err, "pid", pid)

		// Si la comunicación falla, liberamos el dispositivo y movemos el proceso a EXIT.
		freeDevice.IsFree = true
		freeDevice.PID = 0
		models.ConnectedDeviceList.Set(freeDeviceIndex, freeDevice)
		helpers.RemoveSpecificPidFromDevice(deviceName, int(pid))
		MoveProcessToState(pid, models.EstadoExit, false)
	}
}

func ExecuteDUMP(result models.PCBExecuteRequest) {
	pcb, index, exists := models.QueueExec.Find(func(pcb *models.PCB) bool {
		return pcb.PID == result.SyscallRequest.Pid
	})
	if !exists || index == -1 {
		slog.Warn("TODO: ver que pasa en este caso por ahora hago un exit")
		//server.SendJsonResponse(writer, map[string]string{
		//	"action": "exit",
		//})
		return
	}
	DumpServices(uint(pcb.PID), pcb.Size)
	//server.SendJsonResponse(writer, map[string]string{
	//	"action": "continue",
	//})
}
