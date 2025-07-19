package services

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

var (
	nextPID  uint = 0
	pidMutex sync.Mutex
)

func InitProcess(pseudocodeFile string, processSize int, additionalArgs []string) (*models.PCB, error) {
	pseudocodeName := filepath.Base(pseudocodeFile)

	parentPID := -1
	if len(additionalArgs) > 0 {
		parentPIDVal, err := strconv.Atoi(additionalArgs[0])
		if err != nil {
			slog.Warn("No se pudo parsear ParentPID, utilizando valor por defecto -1")
		} else {
			parentPID = parentPIDVal
		}
	}

	pid := generatePID()

	pcb := &models.PCB{
		PID:            pid,
		ParentPID:      parentPID,
		PC:             0,
		ME:             make(map[models.Estado]int),
		MT:             make(map[models.Estado]time.Duration),
		PseudocodePath: pseudocodeName,
		Size:           processSize,
		RafagaEstimada: float32(models.KernelConfig.InitialEstimate),
	}

	TransitionState(pcb, models.EstadoNew)

	models.QueuesMutex.Lock()
	models.QueueNew.Add(pcb)
	models.QueuesMutex.Unlock()

	slog.Info(fmt.Sprintf("## PID %d Se crea el proceso - Estado : NEW", pid))
	StartLongTermScheduler()
	return pcb, nil
}

// requestMemorySpace valida y reserva espacio en memoria en un solo paso.
func requestMemorySpace(pid uint, processSize int, path string) (bool, error) {
	request := models.MemoryRequest{
		PID:  pid,
		Size: processSize,
		Path: path,
	}

	body, err := json.Marshal(request)
	if err != nil {
		return false, fmt.Errorf("error al serializar MemoryRequest: %v", err)
	}

	// El endpoint /cargarpcb ahora valida y crea.
	resp, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/cargarpcb", body)
	if err != nil {
		return false, fmt.Errorf("error enviando request a Memoria: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return true, nil // Éxito
	}

	// Cualquier otro status code se considera un fallo (ej: 500 por falta de espacio)
	return false, nil
}

func generatePID() uint {
	pidMutex.Lock()
	defer pidMutex.Unlock()
	pid := nextPID
	nextPID++
	return pid
}
