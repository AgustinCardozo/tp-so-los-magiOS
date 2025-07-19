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

func ExecuteSyscall(syscallRequest models.SyscallRequest, writer http.ResponseWriter) {
	slog.Info(fmt.Sprintf("## (%d) Solicitó syscall: %s", syscallRequest.Pid, syscallRequest.Type))
	switch syscallRequest.Type {
	case "INIT_PROC":
		if len(syscallRequest.Values) < 2 {
			slog.Error("INIT_PROC necesita 2 parametros: path y tamaño")
			return
		}
		parentPID := syscallRequest.Pid
		pseudocodeFile := syscallRequest.Values[0]
		processSize, err := strconv.Atoi(syscallRequest.Values[1])
		if err != nil {
			slog.Error("Tamaño de proceso inválido", "valor", syscallRequest.Values[1])
			return
		}
		additionalArgs := []string{fmt.Sprintf("%d", parentPID)}
		InitProcess(pseudocodeFile, processSize, additionalArgs)
		if writer != nil {
			server.SendJsonResponse(writer, map[string]interface{}{"action": "continue"})
		}
	case "EXIT":
		EndProcess(syscallRequest.Pid, fmt.Sprintf("Se ejecuta syscall %s", syscallRequest.Type))
		if writer != nil {
			server.SendJsonResponse(writer, map[string]interface{}{"action": "exit"})
		}
	default:
		slog.Error("Invalid syscall type", slog.String("type", syscallRequest.Type))
	}
}

func ExecuteIO(syscallRequest models.SyscallRequest) {
	models.QueuesMutex.Lock()
	pcb, _, pcbFound := FindPCBInAnyQueueProtected(syscallRequest.Pid)
	if !pcbFound {
		slog.Error("No se encontró el PCB para la syscall de IO", "pid", syscallRequest.Pid)
		models.QueuesMutex.Unlock()
		EndProcess(syscallRequest.Pid, "Error interno: PCB no encontrado")
		return
	}
	pcb.LastSyscallRequest = syscallRequest
	models.QueuesMutex.Unlock()

	deviceName := syscallRequest.Values[0]

	_, _, exists := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool { return d.Name == deviceName })
	if !exists {
		slog.Error(fmt.Sprintf("No existe el dispositivo %s", deviceName))
		EndProcess(syscallRequest.Pid, fmt.Sprintf("No se encontró el dispositivo %s", deviceName))
		return
	}

	deviceToUse, index, deviceFound := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return d.Name == deviceName && d.IsFree
	})

	if !deviceFound {
		slog.Debug("Dispositivo ocupado, proceso encolado", "device", deviceName, "pid", syscallRequest.Pid)
		helpers.AddPidForDevice(deviceName, int(syscallRequest.Pid))
		BlockedProcess(syscallRequest.Pid, fmt.Sprintf("Espera de dispositivo %s", deviceName))
		return
	}

	deviceToUse.IsFree = false
	deviceToUse.PID = syscallRequest.Pid
	err := models.ConnectedDeviceList.Set(index, deviceToUse)
	if err != nil {
		slog.Error("Error al marcar dispositivo como ocupado", "error", err)
		AddProcessToReady(pcb)
		return
	}

	sleepTime, _ := strconv.Atoi(syscallRequest.Values[1])
	err = SleepDevice(syscallRequest.Pid, sleepTime, deviceToUse)
	if err != nil {
		slog.Error("Error en la comunicación con el dispositivo de IO", "error", err)
		deviceToUse.IsFree = true
		deviceToUse.PID = 0
		models.ConnectedDeviceList.Set(index, deviceToUse)
		AddProcessToReady(pcb)
	}
}

func ExecuteDUMP(syscallRequest models.SyscallRequest) {
	models.QueuesMutex.RLock()
	pcb, _, exists := FindPCBInAnyQueueProtected(syscallRequest.Pid)
	models.QueuesMutex.RUnlock()
	if !exists {
		slog.Warn("Proceso para DUMP no encontrado")
		return
	}
	DumpServices(uint(pcb.PID), pcb.Size)
}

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
