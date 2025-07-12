package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/services"
)

func PutProcessInSwapHandler(w http.ResponseWriter, r *http.Request) {
	//VALIDACION METODO HTTP
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	//Recibe el PID del proceso a suspender
	var req models.PIDRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		slog.Error("Invalid request", "error", err)
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	err := services.PutProcessInSwap(req.PID)
	if err != nil {
		slog.Error("Error en swap out", "pid", req.PID, "error", err)

		// Determinar el código de error apropiado basado en el mensaje
		errorMsg := err.Error()
		if strings.Contains(errorMsg, "no encontrado") {
			http.Error(w, err.Error(), http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	w.WriteHeader(http.StatusOK) //RESPUESTA
}

func RemoveProcessInSwapHandler(w http.ResponseWriter, r *http.Request) {
	//VALIDACION METODO HTTP
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	//Recibe el PID del proceso a suspender
	var req models.PIDRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		slog.Error("Invalid request", "error", err)
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	err := services.RemoveProcessInSwap(req.PID)
	if err != nil {
		slog.Error("Error en swap in", "pid", req.PID, "error", err)

		// Determinar el código de error apropiado basado en el mensaje
		errorMsg := err.Error()
		if strings.Contains(errorMsg, "no se encuentra en SWAP") {
			http.Error(w, err.Error(), http.StatusNotFound)
		} else if strings.Contains(errorMsg, "no hay suficientes frames libres") {
			http.Error(w, err.Error(), http.StatusInsufficientStorage)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	w.WriteHeader(http.StatusOK) //RESPUESTA
}
