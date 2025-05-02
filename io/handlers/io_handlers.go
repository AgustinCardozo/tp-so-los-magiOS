package handlers

import (
	"encoding/json"
	ioModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/services"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
	"net/http"
)


func SleepHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		//mx_interfaz.Lock()

		//--------- RECIBE ---------

		var deviceRequest models.DeviceRequest

		// Decodifica el request (codificado en formato json).
		err := json.NewDecoder(request.Body).Decode(&deviceRequest)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusInternalServerError)
			return
		}

		//--------- EJECUTA ---------
		services.Sleep(deviceRequest.Pid, deviceRequest.SuspensionTime)

		//--------- RESPUESTA ---------

		response := ioModel.DeviceResponse{
			Pid:    deviceRequest.Pid,
			Reason: "Fin de IO",
		}

		server.SendJsonResponse(writer, response)
		//mx_interfaz.Unlock()
	}
}

type IOHandler struct {
	Service *services.IOService
}

func NewIOHandler(service *services.IOService) *IOHandler {
	return &IOHandler{Service: service}
}

func (h *IOHandler) ManejarIO(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var req models.IORequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	h.Service.ProcesarIO(req.PID, req.Tiempo)

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}