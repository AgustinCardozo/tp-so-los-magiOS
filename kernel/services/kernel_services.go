package services

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

// SleepDevice envía la solicitud de IO al dispositivo y, si la acepta, bloquea el proceso.
func SleepDevice(pid uint, timeSleep int, device ioModel.Device) error {
	var request = models.DeviceRequest{Pid: pid, SuspensionTime: timeSleep}
	body, err := json.Marshal(request)
	if err != nil {
		slog.Error("error al serializar DeviceRequest", "message", err.Error())
		return err
	}

	slog.Debug(fmt.Sprintf("Enviando syscall a dispositivo %s (%s:%d) - PID: %d - Tiempo: %dms",
		device.Name, device.Ip, device.Port, pid, timeSleep))

	response, err := client.DoRequest(device.Port, device.Ip, "POST", "io", body)
	if err != nil {
		return fmt.Errorf("error al enviar request a IO: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(response.Body)
		slog.Error("Respuesta no OK del dispositivo de IO", "status", response.Status, "body", string(bodyBytes))
		return fmt.Errorf("respuesta no OK del dispositivo IO: %s", response.Status)
	}

	// La transición a BLOCKED se hace aquí, DESPUÉS de confirmar que el dispositivo aceptó la tarea.
	BlockedProcess(pid, fmt.Sprintf("IO en dispositivo %s", device.Name))
	return nil
}

// FinishDevice es llamado cuando un dispositivo de IO termina. Libera el dispositivo en la lista del Kernel.
func FinishDevice(port int) (bool, int) {
	deviceRequested, index, found := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return port == d.Port
	})

	if !found {
		slog.Debug("No se encontró el dispositivo que finalizó IO", "port", port)
		return false, -1
	}

	pid := deviceRequested.PID

	if !deviceRequested.IsFree {
		deviceRequested.IsFree = true
		deviceRequested.PID = 0 // Limpiamos el PID del proceso que estaba usando.
		err := models.ConnectedDeviceList.Set(index, deviceRequested)
		if err != nil {
			slog.Error("Error al actualizar estado de dispositivo a libre", "error", err)
			return false, -1
		}
	}
	return true, int(pid)
}

// UnblockSyscallBlocked es llamado cuando una operación de bloqueo (como IO) finaliza.
func UnblockSyscallBlocked(pid uint) {
	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	pcb, _, found := FindPCBInAnyQueueProtected(pid)
	if !found {
		slog.Warn("Se intentó desbloquear un proceso que ya no existe", "pid", pid)
		return
	}

	if pcb.EstadoActual == models.EstadoBlocked {
		slog.Debug("Proceso encontrado en BLOCKED para desbloquear", "pid", pid)
		MoveProcessToStateProtected(pid, models.EstadoReady)
		NotifyToReady()
	} else if pcb.EstadoActual == models.EstadoSuspendidoBlocked {
		slog.Debug("Proceso encontrado en SUSP_BLOCKED para desbloquear", "pid", pid)
		MoveProcessToStateProtected(pid, models.EstadoSuspendidoReady)
		NotifyToMediumScheduler()
	} else {
		slog.Warn("Se intentó desbloquear un proceso que no estaba en un estado bloqueado válido", "pid", pid, "estado", pcb.EstadoActual)
	}
}

// StartSuspensionTimer inicia el contador para una posible suspensión.
func StartSuspensionTimer(pcb *models.PCB) {
	time.Sleep(time.Duration(models.KernelConfig.SuspensionTime) * time.Millisecond)

	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	// Re-verificamos el estado del proceso ANTES de suspenderlo.
	pcbActual, _, found := FindPCBInAnyQueueProtected(pcb.PID)
	if !found {
		return // El proceso ya no existe.
	}

	if pcbActual.EstadoActual == models.EstadoBlocked {
		slog.Info(fmt.Sprintf("## (%d) - Proceso pasa a SUSP.BLOCKED por timer", pcb.PID))
		MoveProcessToStateProtected(pcb.PID, models.EstadoSuspendidoBlocked)
		NotifyToMediumScheduler()
	}
}
