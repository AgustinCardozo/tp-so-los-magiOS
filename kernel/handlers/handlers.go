package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
	"log/slog"
)

var (
	ConnectedIOs   = make(map[string]models.IoModule)
	modulesLock    = &sync.Mutex{}
)

func HandleIoHandshake(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var mod models.IoModule
	err := json.NewDecoder(r.Body).Decode(&mod)
	if err != nil {
		slog.Error("Error decodificando handshake:", err)
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	modulesLock.Lock()
	ConnectedIOs[mod.Name] = mod
	modulesLock.Unlock()

	slog.Info(fmt.Sprintf("IO conectado: %s (%s:%d)", mod.Name, mod.IP, mod.Port))
	server.SendJsonResponse(w, "OK")
}

func HandleCpuHandshake(w http.ResponseWriter, r *http.Request) {
	//slog.Info("Recibiendo handshake de la CPU")
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var cpuData struct {
		ID    string `json:"id"`
		IP    string `json:"ip"`
		Port  int    `json:"port"`
	}

	err := json.NewDecoder(r.Body).Decode(&cpuData)
	if err != nil {
		http.Error(w, "Error al decodificar JSON", http.StatusBadRequest)
		return
	}

	slog.Info(fmt.Sprintf("Handshake recibido de CPU %s (%s:%d)", cpuData.ID, cpuData.IP, cpuData.Port))

	// Guardar la CPU conectada
	models.ConnectedCPUs[cpuData.ID] = models.CPUInfo{
		IP:   cpuData.IP,
		Port: cpuData.Port,
	}

	w.WriteHeader(http.StatusOK)
}
func HandleSendInterrupt(w http.ResponseWriter, r *http.Request){}
func HandleSendProcess(w http.ResponseWriter, r *http.Request){}

