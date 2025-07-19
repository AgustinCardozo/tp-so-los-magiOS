package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	ioModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
)

func FinishExecIOHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var req ioModels.DeviceResponse
		err := json.NewDecoder(request.Body).Decode(&req)
		if err != nil {
			slog.Warn("Error al decodificar PID desde IO", "error", err)
			http.Error(writer, "PID inválido", http.StatusBadRequest)
			return
		}

		// Libera el dispositivo que terminó la IO
		isSuccess, pid := services.FinishDevice(req.Port)
		if !isSuccess {
			slog.Error("Error al liberar el dispositivo. Qué rompimos? :(", "port", req.Port)
			http.Error(writer, "Error interno al liberar dispositivo", http.StatusInternalServerError)
			return
		}

		slog.Debug("Solicitud de finalización de IO recibida", "pid", pid, "motivo", req.Reason)

		// Desbloquea el proceso que estaba en IO
		services.UnblockSyscallBlocked(uint(pid))

		// Ahora que el dispositivo está libre, intenta procesar el siguiente en la cola de espera para ESE dispositivo
		ProcessNextWaitingDevice(req.Name, writer)

		writer.WriteHeader(http.StatusOK)
	}
}

// ProcessNextWaitingDevice busca si hay algún proceso esperando por el tipo de dispositivo que se acaba de liberar
// y, si lo hay, lo manda a ejecutar su IO.
func ProcessNextWaitingDevice(deviceName string, writer http.ResponseWriter) {
	// Tomamos el lock para proteger el acceso a la cola de espera
	models.QueuesMutex.Lock()
	pidWaiting, found := helpers.GetAndRemoveOnePidForDevice(deviceName)
	models.QueuesMutex.Unlock()

	if !found {
		slog.Debug("No hay más procesos esperando por el dispositivo", "device", deviceName)
		return
	}

	slog.Debug("Se encontró un proceso esperando por el dispositivo", "pid", pidWaiting, "device", deviceName)

	// El PCB ya debería estar en BLOCKED, necesitamos encontrarlo para obtener la info de la syscall
	pcb, _, pcbFound := services.FindPCBInAnyQueue(uint(pidWaiting))
	if !pcbFound {
		slog.Error("No se encontró el PCB del proceso que esperaba la IO", "pid", pidWaiting)
		return
	}

	// Lo manda a ejecutar la IO. El servicio se encargará de encontrar un dispositivo libre.
	// Como esta lógica se dispara cuando una IO termina, sabemos que hay al menos uno libre.
	services.ExecuteIO(models.PCBExecuteRequest{
		SyscallRequest: pcb.LastSyscallRequest,
	})
}
