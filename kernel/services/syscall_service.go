package services

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

// ExecuteSyscall centraliza el manejo de syscalls NO bloqueantes.
func ExecuteSyscall(syscallRequest models.SyscallRequest, writer http.ResponseWriter) {
	slog.Info(fmt.Sprintf("## (%d) Solicitó syscall: %s", syscallRequest.Pid, syscallRequest.Type))
	switch syscallRequest.Type {
	case "INIT_PROC":
		if len(syscallRequest.Values) < 2 {
			slog.Error("INIT_PROC necesita 2 parametros: path y tamaño")
			if writer != nil {
				http.Error(writer, "Parametros insuficientes", http.StatusBadRequest)
			}
			return
		}
		parentPID := syscallRequest.Pid
		pseudocodeFile := syscallRequest.Values[0]
		processSize, err := strconv.Atoi(syscallRequest.Values[1])
		if err != nil {
			slog.Error("Tamaño de proceso inválido", "valor", syscallRequest.Values[1])
			if writer != nil {
				http.Error(writer, "Tamaño de proceso inválido", http.StatusBadRequest)
			}
			return
		}
		additionalArgs := []string{fmt.Sprintf("%d", parentPID)}
		_, err = InitProcess(pseudocodeFile, processSize, additionalArgs)
		if err != nil {
			if writer != nil {
				http.Error(writer, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		if writer != nil {
			server.SendJsonResponse(writer, map[string]interface{}{"action": "continue"})
		}

	case "EXIT": // EXIT es manejado por el STS, esta rama no debería ejecutarse desde ahí.
		EndProcess(syscallRequest.Pid, fmt.Sprintf("Se ejecuta syscall %s", syscallRequest.Type))
		if writer != nil {
			server.SendJsonResponse(writer, map[string]interface{}{"action": "exit"})
		}

	default:
		slog.Error("Invalid syscall type", slog.String("type", syscallRequest.Type))
		if writer != nil {
			http.Error(writer, fmt.Sprintf("Tipo de syscall inválido: %s", syscallRequest.Type), http.StatusBadRequest)
		}
	}
}

// ExecuteIO maneja la lógica de la syscall de I/O.
func ExecuteIO(result models.PCBExecuteRequest) {
	models.QueuesMutex.Lock() // Bloqueamos para proteger el acceso a las colas y al PCB
	pcb, _, pcbFound := FindPCBInAnyQueueProtected(result.SyscallRequest.Pid)
	if !pcbFound {
		slog.Error("No se encontró el PCB para la syscall de IO", "pid", result.SyscallRequest.Pid)
		models.QueuesMutex.Unlock()
		EndProcess(result.SyscallRequest.Pid, "Error interno: PCB no encontrado")
		return
	}
	// Guardamos la request en el PCB por si necesita ser re-ejecutada (si el dispositivo está ocupado)
	pcb.LastSyscallRequest = result.SyscallRequest
	models.QueuesMutex.Unlock()

	deviceName := result.SyscallRequest.Values[0]

	// Validar que el tipo de dispositivo exista
	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool { return d.Name == deviceName })
	if !exists {
		slog.Error(fmt.Sprintf("No existe el dispositivo %s en el sistema", deviceName))
		EndProcess(result.SyscallRequest.Pid, fmt.Sprintf("No se encontró el dispositivo %s", deviceName))
		return
	}

	// Buscar un dispositivo libre de ese tipo
	deviceToUse, index, deviceFound := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return d.Name == deviceName && d.IsFree
	})

	if !deviceFound {
		slog.Debug("Dispositivo ocupado, proceso encolado en espera", "device", deviceName, "pid", result.SyscallRequest.Pid)
		models.QueuesMutex.Lock()
		helpers.AddPidForDevice(deviceName, int(result.SyscallRequest.Pid))
		models.QueuesMutex.Unlock()
		BlockedProcess(result.SyscallRequest.Pid, fmt.Sprintf("Espera de dispositivo %s", deviceName))
		return
	}

	// Si se encontró un dispositivo libre, marcarlo como ocupado
	deviceToUse.IsFree = false
	deviceToUse.PID = result.SyscallRequest.Pid
	err := models.ConnectedDeviceList.Set(index, deviceToUse)
	if err != nil {
		slog.Error("Error al marcar dispositivo como ocupado", "error", err)
		AddProcessToReady(pcb)
		return
	}

	sleepTime, _ := strconv.Atoi(result.SyscallRequest.Values[1])
	// La llamada a SleepDevice es bloqueante hasta que el IO confirma recepción, luego pasa el proceso a BLOCKED.
	err = SleepDevice(result.SyscallRequest.Pid, sleepTime, deviceToUse)
	if err != nil {
		slog.Error("Error en la comunicación con el dispositivo de IO", "error", err)
		// Si falla la comunicación, liberamos el dispositivo y devolvemos el proceso a READY
		deviceToUse.IsFree = true
		deviceToUse.PID = 0
		models.ConnectedDeviceList.Set(index, deviceToUse)
		AddProcessToReady(pcb)
	}
}

// ExecuteDUMP maneja la lógica de la syscall DUMP_MEMORY.
func ExecuteDUMP(result models.PCBExecuteRequest) {
	models.QueuesMutex.RLock()
	pcb, _, exists := FindPCBInAnyQueueProtected(result.SyscallRequest.Pid)
	models.QueuesMutex.RUnlock()

	if !exists {
		slog.Warn("Proceso para DUMP no encontrado")
		return
	}
	DumpServices(uint(pcb.PID), pcb.Size)
}

// DumpServices es la implementación de la syscall DUMP_MEMORY.
func DumpServices(pid uint, size int) {
	var request = memoriaModel.DumpMemoryRequest{Pid: pid, Size: size}
	body, err := json.Marshal(request)
	if err != nil {
		slog.Error("error al serializar DumpMemoryRequest", "message", err.Error())
		return
	}

	BlockedProcess(pid, "dumping services")

	response, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/dump-memory", body)
	if err != nil || response.StatusCode != http.StatusOK {
		slog.Error("Error en la solicitud de DUMP a memoria", "error", err)
		EndProcess(pid, "Error en DUMP_MEMORY")
		return
	}
	defer response.Body.Close()

	UnblockSyscallBlocked(pid)
}
