package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/services"
)

func EndProcessHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var pid uint
	if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
		slog.Error("Invalid request en EndProcessHandler", "error", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// El servicio ClearMemoryProcess se encarga de la concurrencia y toda la lógica de limpieza.
	services.ClearMemoryProcess(pid)

	w.WriteHeader(http.StatusOK)
}
