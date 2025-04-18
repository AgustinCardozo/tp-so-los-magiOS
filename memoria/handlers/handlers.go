package handlers

import (
	"fmt"
	"io/ioutil"
	"net/http"
	"log/slog"
	"encoding/json"
)
func InitMemoryHandler(w http.ResponseWriter, r *http.Request) {
	body, err := ioutil.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Error al leer los parámetros", http.StatusBadRequest)
		return
	}

	//ejemplo: {"pseudocode_file": "path/to/file", "process_size": 1024}
	var initParams struct {
		PseudocodeFile string `json:"pseudocode_file"`
		ProcessSize    int    `json:"process_size"`
	}

	err = json.Unmarshal(body, &initParams)
	if err != nil {
		http.Error(w, "Error al procesar los parámetros", http.StatusBadRequest)
		return
	}

	// Simulamos cargar el proceso en la Memoria
	err = loadProcessToMemory(initParams.PseudocodeFile, initParams.ProcessSize)
	if err != nil {
		http.Error(w, fmt.Sprintf("Error al cargar el proceso en memoria: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status": "OK", "message": "Proceso cargado correctamente en Memoria"}`))

	slog.Info("Proceso cargado correctamente en Memoria")
}

func loadProcessToMemory(pseudocodeFile string, processSize int) error {
	// Simulado
	slog.Info(fmt.Sprintf("Cargando el archivo %s con tamaño %d en Memoria", pseudocodeFile, processSize))
	return nil
}

func HandleMemoryRequests(w http.ResponseWriter, r *http.Request) {
	body, err := ioutil.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Error al leer la solicitud", http.StatusBadRequest)
		return
	}

	//..... 

	slog.Info(fmt.Sprintf("Solicitud de Memoria recibida: %s", string(body)))

	// Responder al cliente (Kernel o CPU)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status": "OK", "message": "Memoria procesada correctamente"}`))
}
