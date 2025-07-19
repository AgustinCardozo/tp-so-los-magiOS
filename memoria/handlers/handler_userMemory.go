package handlers

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
)

// Estructura para recibir la request del kernel
type UserMemoryRequest struct {
	PID  uint `json:"PID"`
	Size int  `json:"Size"`
}

// UserMemoryCapacityHandler es obsoleto, la lógica fue integrada en ReserveMemoryHandler.
// Se mantiene por si se decide reactivar el flujo de dos pasos, pero no debería ser llamado.
func UserMemoryCapacityHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var req UserMemoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		slog.Error("Invalid request", "error", err)
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	slog.Debug("Verificando capacidad de memoria (flujo obsoleto)", "PID", req.PID, "Size", req.Size)

	pageSize := models.MemoryConfig.PageSize
	pageCount := int(math.Ceil(float64(req.Size) / float64(pageSize)))

	models.GlobalMemoryLock.Lock()
	freeFramesCount := 0
	for _, free := range models.FreeFrames {
		if free {
			freeFramesCount++
		}
	}
	models.GlobalMemoryLock.Unlock()

	if freeFramesCount < pageCount {
		slog.Debug("Memoria insuficiente", "PID", req.PID, "necesita", pageCount, "libres", freeFramesCount)
		http.Error(w, "Memoria insuficiente", http.StatusConflict) // 409 Conflict es más semántico
		return
	}

	slog.Debug("Capacidad de memoria verificada exitosamente", "PID", req.PID)
	w.WriteHeader(http.StatusOK)
}
