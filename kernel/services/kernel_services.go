package services

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/list"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func DispatchIORequest(pid uint, timeSleep int, device ioModel.Device) error {
	// Crea y codifica la request
	var request = models.DeviceRequest{Pid: pid, SuspensionTime: timeSleep}
	body, err := json.Marshal(request)
	if err != nil {
		slog.Error("error al serializar DeviceRequest", "error", err)
		return err
	}

	slog.Info(fmt.Sprintf("## (%d) - Enviando solicitud de IO a %s", pid, device.Name))
	_, err = client.DoRequest(device.Port, device.Ip, "POST", "io", body)

	// Si DoRequest devuelve un error, es porque el dispositivo está caído o inaccesible.
	if err != nil {
		slog.Error(fmt.Sprintf("Error de conexión con dispositivo de IO %s", device.Name), "pid", pid, "error", err)

		// Se toma el lock para modificar el estado del sistema de forma atómica.
		models.SchedulerMutex.Lock()
		defer models.SchedulerMutex.Unlock()

		// 1. Remover el dispositivo caído de la lista de conectados del kernel.
		// Esto previene que el planificador intente volver a usarlo.
		models.ConnectedDeviceList.RemoveWhere(func(d ioModel.Device) bool {
			return d.Port == device.Port
		})
		slog.Warn("Dispositivo caído detectado. Eliminado de la lista de conectados.", "device_name", device.Name, "port", device.Port)

		// 2. Finalizar el proceso que originó el error.
		pcb, _, found := FindPCBInAnyQueue(pid)
		if found {
			EndProcess(pcb, "Fallo de comunicación con dispositivo de IO")
		}

		// 3. Verificar si quedan otras instancias de este tipo de dispositivo.
		_, _, remainingInstanceFound := models.ConnectedDeviceList.Find(func(d ioModel.Device) bool {
			return d.Name == device.Name
		})

		// 4. Si era el último, finalizar a TODOS los demás procesos que estaban en la cola de espera.
		if !remainingInstanceFound {
			slog.Warn("Era la última instancia del dispositivo. Finalizando procesos huérfanos en espera...", "device_name", device.Name)

			waitingPids, pidsFound := helpers.GetPidsForDevice(device.Name)
			if pidsFound {
				for _, waitingPid := range waitingPids {
					// Nos aseguramos de no intentar finalizar un proceso que ya se está tratando.
					if uint(waitingPid) != pid {
						EndProcessByPID(uint(waitingPid), fmt.Sprintf("Dispositivo %s ya no existe en el sistema", device.Name))
					}
				}
				// Se limpia la lista de espera para este tipo de dispositivo.
				helpers.RemoveDeviceFromWaiting(device.Name)
			}
		}

		// 5. Notificar a los planificadores para que procesen los cambios de estado (nuevos EXIT, posibles CPU libres).
		StartLongTermScheduler()
		NotifyToReady()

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

func EndProcess(pcb *models.PCB, reason string) {
	// Verificamos si el proceso ya está en EXIT para evitar doble procesamiento.
	if pcb.EstadoActual == models.EstadoExit {
		slog.Warn("Se intentó finalizar un proceso que ya estaba en EXIT.", "pid", pcb.PID)
		return
	}

	// 1. Remover el PCB de cualquier cola en la que se encuentre.
	// Esto es crucial para evitar que otra parte del sistema lo siga viendo.
	queues := []*list.ArrayList[*models.PCB]{
		models.QueueNew, models.QueueReady, models.QueueExec,
		models.QueueBlocked, models.QueueSuspReady, models.QueueSuspBlocked,
	}

	for _, q := range queues {
		q.RemoveWhere(func(p *models.PCB) bool {
			return p.PID == pcb.PID
		})
	}

	// 2. Limpiamos al proceso de cualquier lista de espera de IO.
	helpers.RemovePidFromAllWaitingLists(int(pcb.PID))

	// 3. Realizamos la transición de estado final.
	TransitionState(pcb, models.EstadoExit)

	// 4. Añadimos el proceso a la cola de EXIT para su procesamiento final.
	models.QueueExit.Add(pcb)

	// 5. Notificamos al planificador de largo plazo.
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

	if err != nil || response.StatusCode != 200 {
		slog.Error(fmt.Sprintf("error en la solicitud DUMP_MEMORY a memoria: %v", err))
		models.SchedulerMutex.Lock()
		defer models.SchedulerMutex.Unlock() // Usar defer para garantizar la liberación del lock
		EndProcessByPID(pid, "Error en DUMP_MEMORY")
		return
	}

	// El resto de la lógica solo se ejecuta si la respuesta de memoria fue exitosa.
	var dumpMemoryResponse memoriaModel.DumpMemoryResponse
	responseBody, _ := io.ReadAll(response.Body)
	defer response.Body.Close()

	err = json.Unmarshal(responseBody, &dumpMemoryResponse)
	if err != nil {
		slog.Error(fmt.Sprintf("error parseando el JSON de DUMP_MEMORY: %v", err))
		// Aunque la memoria hizo el dump, si no podemos leer la respuesta,
		// es mejor finalizar el proceso para evitar inconsistencias.
		models.SchedulerMutex.Lock()
		defer models.SchedulerMutex.Unlock()
		EndProcessByPID(pid, "Error en respuesta de DUMP_MEMORY")
		return
	}

	slog.Debug(fmt.Sprintf("Respuesta de DUMP_MEMORY: %s", dumpMemoryResponse.Result))

	// Bloquear, mover el proceso a READY, y luego desbloquear.
	models.SchedulerMutex.Lock()
	// Se actualiza la llamada para usar la nueva firma de la función
	isSuccess, movedToReady, errorMessage := UnblockSyscallBlocked(pid)
	models.SchedulerMutex.Unlock()

	if !isSuccess {
		slog.Error(errorMessage)
		// Si no se pudo desbloquear, el proceso probablemente ya fue finalizado por otra causa.
		return
	}

	// Notificar al planificador de corto plazo SIEMPRE que un proceso pase a READY.
	if movedToReady {
		NotifyToReady()
	}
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

func UnblockSyscallBlocked(pid uint) (bool, bool, string) {
	// 1. Prioridad: Buscar en la cola de bloqueados
	pcb, index, found := models.QueueBlocked.Find(func(pcb *models.PCB) bool {
		return pcb.PID == pid
	})

	if found {
		_, success, err := MoveProcessToState(pid, models.EstadoReady, false)
		if !success || err != nil {
			return false, false, fmt.Sprintf("Error al mover proceso a READY: %v", err)
		}
		slog.Info(fmt.Sprintf("## (%d) finalizó IO y pasa a READY", pid))
		return true, true, ""
	}
	// 2. Buscar en la cola de bloqueados y suspendidos.
	pcb, index, found = models.QueueSuspBlocked.Find(func(pcb *models.PCB) bool {
		return pcb.PID == pid
	})

	if !found {
		errorMessage := fmt.Sprintf("Proceso %d no encontrado en ninguna cola de bloqueados (Blocked, Suspended-Blocked).", pid)
		return false, false, errorMessage
	}

	slog.Debug(fmt.Sprintf("Proceso %d desbloqueado de QueueSuspBlocked.", pid))
	models.QueueSuspBlocked.Remove(index)

	// Cambiar estado y pasar a SUSPENDED_READY.
	TransitionState(pcb, models.EstadoSuspendidoReady)
	models.QueueSuspReady.Add(pcb)
	slog.Debug("Proceso agregado a la cola SUSPENDED_READY", "pid", pid)

	NotifyToMediumScheduler()

	return true, false, "" // success=true, movedToReady=false
}

// EndProcessByPID busca un proceso por su PID y lo envía a EXIT.
// Es un wrapper seguro para ser llamado desde handlers.
func EndProcessByPID(pid uint, reason string) {
	models.SchedulerMutex.Lock()
	defer models.SchedulerMutex.Unlock()
	EndProcessByPID_unsafe(pid, reason)
}

func EndProcessByPID_unsafe(pid uint, reason string) {
	pcb, _, found := FindPCBInAnyQueue(pid)
	if !found {
		slog.Warn("Se intentó finalizar un proceso que ya no existe.", "pid", pid, "reason", reason)
		return
	}
	EndProcess(pcb, reason)
}
