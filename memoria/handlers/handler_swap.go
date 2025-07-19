package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/services"
)

func PutProcessInSwapHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var req models.PIDRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		slog.Error("Invalid request en PutProcessInSwapHandler", "error", err)
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// El servicio se encarga del retardo de SWAP y la lógica de escritura en archivo.
	if err := services.PutProcessInSwap(req.PID); err != nil {
		slog.Error("Error al mover proceso a SWAP", "pid", req.PID, "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func RemoveProcessInSwapHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var req models.PIDRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		slog.Error("Invalid request en RemoveProcessInSwapHandler", "error", err)
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// El servicio valida si hay espacio, realiza la carga desde el archivo y aplica el retardo.
	if err := services.RemoveProcessInSwap(req.PID); err != nil {
		slog.Warn("No se pudo remover proceso de SWAP", "pid", req.PID, "error", err)
		// Si no se puede (ej. no hay memoria), se informa al Kernel con un código de error.
		http.Error(w, err.Error(), http.StatusConflict) // 409 Conflict
		return
	}

	w.WriteHeader(http.StatusOK)
}
