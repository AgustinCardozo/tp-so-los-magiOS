package services

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func DispatchIORequest(pid uint, timeSleep int, device ioModel.Device) error {
	//Crea y codifica la request
	var request = models.DeviceRequest{Pid: pid, SuspensionTime: timeSleep}
	body, err := json.Marshal(request)
	if err != nil {
		slog.Error("error al serializar DeviceRequest", "error", err)
		return err
	}

	slog.Info(fmt.Sprintf("## (%d) - Enviando solicitud de IO a %s", pid, device.Name))

	_, err = client.DoRequest(device.Port, device.Ip, "POST", "io", body)

	// Si DoRequest devuelve un error, el dispositivo está caído.
	if err != nil {
		slog.Error(fmt.Sprintf("Error de conexión con dispositivo de IO %s", device.Name), "pid", pid, "error", err)
		models.SchedulerMutex.Lock()
		defer models.SchedulerMutex.Unlock()
		// Finalizamos el proceso que intentaba usar el dispositivo caído.
		pcb, _, found := FindPCBInAnyQueue(pid)
		if found && pcb.EstadoActual == models.EstadoBlocked {
			EndProcess(pcb, "Fallo de comunicación con dispositivo de IO")
		}
		return err
	}
	return nil
}

func ExecuteSyscall(syscallRequest models.SyscallRequest, writer http.ResponseWriter) {
	syscallName := syscallRequest.Type
	slog.Info(fmt.Sprintf("## %d - Solicitó syscall: %s", syscallRequest.Pid, syscallName))
	switch syscallName {
	case "INIT_PROC":
		if len(syscallRequest.Values) < 2 {
			slog.Error("INIT_PROC necesita 2 parametros: path y tamaño")
			http.Error(writer, "Parametros insuficientes", http.StatusBadRequest)
			return
		}

		parentPID := syscallRequest.Pid

		pseudocodeFile := syscallRequest.Values[0]
		processSize, err := strconv.Atoi(syscallRequest.Values[1])
		if err != nil {
			slog.Error("Tamaño de proceso inválido", "valor", syscallRequest.Values[1])
			http.Error(writer, "Tamaño de proceso inválido", http.StatusBadRequest)
			return
		}

		// Paso en pid del padre como primer argumento
		additionalArgs := []string{fmt.Sprintf("%d", parentPID)}
		pcb, err := InitProcess(pseudocodeFile, processSize, additionalArgs)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusInternalServerError)
			return
		}

		slog.Debug("Proceso inicializado correctamente", "PID", pcb.PID)

		server.SendJsonResponse(writer, map[string]interface{}{
			"action": "continue",
		})
	case "EXIT":
		// Enviamos la respuesta a la CPU para que sepa que el proceso debe terminar.
		server.SendJsonResponse(writer, map[string]interface{}{
			"action": "exit",
		})
	default:
		slog.Error("Invalid syscall type", slog.String("type", syscallName))
		http.Error(writer, fmt.Sprintf("Tipo de syscall inválido: %s", syscallName), http.StatusBadRequest)
		//panic(fmt.Sprintf("Invalid syscall type: %s", syscallName))
	}
}

// endProcess_unsafe mueve un proceso a EXIT sin notificar al planificador.
// Asume que SchedulerMutex ya está bloqueado por quien la llama.
func endProcess_unsafe(pcb *models.PCB, reason string) {
	_, _, err := MoveProcessToState(pcb.PID, models.EstadoExit, false)
	if err != nil {
		slog.Error(fmt.Sprintf("No se pudo mover el proceso <%d> a EXIT", pcb.PID), "error", err)
	}
}

// EndProcess es la forma segura y pública de finalizar un proceso desde un contexto sin lock.
// Bloquea el mutex, mueve el proceso y notifica al Planificador de Largo Plazo.
func EndProcess(pcb *models.PCB, reason string) {
	models.SchedulerMutex.Lock()
	_, _, err := MoveProcessToState(pcb.PID, models.EstadoExit, false)
	models.SchedulerMutex.Unlock() // Se libera el lock inmediatamente después de la operación crítica.

	if err != nil {
		// El PCB no se pudo mover, no hay nada que notificar.
		return
	}

	// Se notifica al planificador DESPUÉS de haber liberado el mutex.
	StartLongTermScheduler()
}

func BlockedProcess(pid uint, reason string) {
	slog.Debug(fmt.Sprintf("[%d] Se bloquea el proceso el proceso - Motivo: %s", pid, reason))
	// Para que un proceso se bloquee tiene que estar en ejecución.
	pcb, index, exists := models.QueueExec.Find(func(pcb *models.PCB) bool {
		return pcb.PID == pid
	})

	if index == -1 || !exists {
		slog.Error(fmt.Sprintf("No se encontro  el proceso <%d>", index))
		return
	}

	//if strings.Contains(reason, "no se encuentra disponible") {
	//	pcb.PC--
	//	err := models.QueueExec.Set(index, pcb)
	//	if err != nil {
	//		slog.Error(fmt.Sprintf("error al modificar el proceso %d", pcb.PID))
	//	}
	//}
	//models.QueueExec.Remove(index)

	pcb, isSuccess, err := MoveProcessToState(pcb.PID, models.EstadoBlocked, false)
	//pcb.EstadoActual = models.EstadoBlocked
	if !isSuccess || err != nil {
		slog.Error(fmt.Sprintf("No se encontro el proceso <%d>", pid))
		return
	}

	// LOG OBLIGATORIO DE BLOQUEO POR IO
	slog.Info(fmt.Sprintf("## (%d) - Bloqueado por IO: %s", pid, reason))

	//cpu := models.ConnectedCpuMap.GetCPUByPid(pcb.PID)
	//
	//if cpu != nil {
	//	//	slog.Error(fmt.Sprintf("No se encontro la CPU para el proceso <%d>", pid))
	//	models.ConnectedCpuMap.MarkAsFree(strconv.Itoa(cpu.Id))
	//}

	StartSuspensionTimer(pcb)
}

func DumpServices(pid uint, size int) {
	var request = memoriaModel.DumpMemoryRequest{Pid: pid, Size: size}
	body, err := json.Marshal(request)

	if err != nil {
		slog.Error("error", slog.String("message", err.Error()))
		return
	}

	response, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/dump-memory", body)
	var dumpMemoryResponse memoriaModel.DumpMemoryResponse

	if err != nil || response.StatusCode != 200 {
		slog.Error(fmt.Sprintf("error: %v", err))
		models.SchedulerMutex.Lock()
		EndProcessByPID(pid, "Error en DUMP_MEMORY")
		models.SchedulerMutex.Unlock()
		return
	}

	responseBody, _ := io.ReadAll(response.Body)
	slog.Debug(fmt.Sprintf("Response: %s", string(responseBody)))

	err = json.Unmarshal(responseBody, &dumpMemoryResponse)
	if err != nil {
		slog.Error(fmt.Sprintf("error parseando el JSON: %v", err))
		return
	}

	isSuccess, errorMessage := UnblockSyscallBlocked(pid)

	if !isSuccess {
		slog.Error(errorMessage)
		return
	}

	slog.Debug(fmt.Sprintf("Response: %s", dumpMemoryResponse.Result))
}

func FinishDevice(port int) (bool, int) {
	deviceRequested, index, _ := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
		return port == d.Port && !d.IsFree
	})

	if index == -1 {
		slog.Debug("No se encontró el dispositivo")
		return false, -1
	}

	deviceRequested.IsFree = true

	err := models.ConnectedDeviceList.Set(index, deviceRequested)
	if err != nil {
		slog.Error(fmt.Sprintf("error: %v", err))
		return false, -1
	}

	return true, int(deviceRequested.PID)
}

func UnblockSyscallBlocked(pid uint) (bool, string) {
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()
	// 1. Prioridad: Buscar en la cola de bloqueados
	pcb, index, found := models.QueueBlocked.Find(func(pcb *models.PCB) bool {
		return pcb.PID == pid
	})

	if found {
		models.QueueBlocked.Remove(index)
		slog.Info(fmt.Sprintf("## (%d) finalizó IO y pasa a READY", pid))
		TransitionState(pcb, models.EstadoReady)
		AddProcessToReady(pcb)
		NotifyToReady()
		return true, ""
	}

	// 2. Buscar en la cola de bloqueados y suspendidos.
	// Para procesos que terminaron su I/O mientras estaban en SWAP.
	pcb, index, found = models.QueueSuspBlocked.Find(func(pcb *models.PCB) bool {
		return pcb.PID == pid
	})

	if !found {
		errorMessage := fmt.Sprintf("Proceso %d no encontrado en ninguna cola de bloqueados (IO, Blocked, Suspended-Blocked).", pid)
		return false, errorMessage
	}

	slog.Debug(fmt.Sprintf("Proceso %d desbloqueado de QueueSuspBlocked.", pid))
	models.QueueSuspBlocked.Remove(index)

	// Cambiar estado y pasar a SUSPENDED_READY.
	TransitionState(pcb, models.EstadoSuspendidoReady)
	models.QueueSuspReady.Add(pcb)
	slog.Debug("Proceso agregado a la cola SUSPENDED_READY", "pid", pid)

	NotifyToMediumScheduler()

	return true, ""
}

// EndProcessByPID busca un proceso por su PID y lo envía a EXIT.
// Es un wrapper seguro para ser llamado desde handlers.
func EndProcessByPID(pid uint, reason string) {
	pcb, _, found := FindPCBInAnyQueue(pid)
	if !found {
		slog.Warn("Se intentó finalizar un proceso que ya no existe.", "pid", pid, "reason", reason)
		return
	}
	// Llama a la función EndProcess existente que ya maneja la lógica correctamente.
	EndProcess(pcb, reason)
}
