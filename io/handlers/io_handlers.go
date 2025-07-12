package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/services"
	kernelModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func SleepHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		ioModel.DeviceMutex.Lock()
		defer ioModel.DeviceMutex.Unlock()

		//--------- RECIBE ---------
		var deviceRequest kernelModel.DeviceRequest

		// Decodifica el request (codificado en formato json).
		err := json.NewDecoder(request.Body).Decode(&deviceRequest)
		if err != nil {
			slog.Error("Error al decodificar request de IO", "error", err)
			http.Error(writer, "Error al decodificar request", http.StatusBadRequest)
			return
		}

		// Validar que el PID sea válido
		if deviceRequest.Pid == 0 {
			slog.Error("PID inválido en request de IO")
			http.Error(writer, "PID inválido", http.StatusBadRequest)
			return
		}

		//--------- EJECUTA ---------
		go services.Sleep(deviceRequest.Pid, deviceRequest.SuspensionTime)

		//--------- RESPUESTA ---------
		response := ioModel.DeviceResponse{
			Pid:    deviceRequest.Pid,
			Reason: "Solicitud recibida", //"Fin de IO",
			Port:   ioModel.IoConfig.PortIo,
		}

		server.SendJsonResponse(writer, response)
	}
}
