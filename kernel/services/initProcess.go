package services

import (
	"fmt"
	"encoding/json"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

func InitializeMemoryProcess(pseudocodeFile string, processSize int, additionalArgs []string) error {
	initParams := struct {
		PseudocodeFile string   `json:"pseudocode_file"`
		ProcessSize    int      `json:"process_size"`
		Args           []string `json:"args"`
	}{
		PseudocodeFile: pseudocodeFile,
		ProcessSize:    processSize,
		Args:           additionalArgs,
	}

	// Convertir los parámetros a JSON
	paramsJSON, err := json.Marshal(initParams)
	if err != nil {
		return fmt.Errorf("error al convertir parámetros a JSON: %v", err)
	}

	// Enviar la solicitud HTTP POST a Memoria para inicializar el proceso
	_, err = client.DoRequest(models.ConfigKernel.PortMemory, models.ConfigKernel.IpMemory, "POST", "init", paramsJSON)
	if err != nil {
		return fmt.Errorf("error al conectar con Memoria: %v", err)
	}

	return nil
}