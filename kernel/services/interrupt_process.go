package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

// SendInterruption envía la solicitud de interrupción a una CPU específica.
func SendInterruption(pid uint, portCpu int, ipCpu string) {
	slog.Debug("Iniciando pedido de interrupción del proceso", "PID", pid)
	bodyRequest, err := json.Marshal(pid)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al pasar a formato json el pid: %v", err))
		return
	}
	url := fmt.Sprintf("http://%s:%d/cpu/interrupt", ipCpu, portCpu)
	slog.Debug("Enviando PID a cpu", slog.String("url", url))

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(bodyRequest))
	if err != nil {
		slog.Error("Error enviando el PID a ip:%s puerto:%d", ipCpu, portCpu)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		slog.Debug("CPU respondió OK para desalojar el PCB")
	} else {
		slog.Warn("CPU respondió con error al desalojar el PCB", slog.Int("status", resp.StatusCode))
	}
}

// GetPCBConMayorRafagaRestante busca en la cola de EXEC el proceso con el mayor tiempo de ráfaga restante.
func GetPCBConMayorRafagaRestante() *models.PCB {
	models.QueuesMutex.RLock()
	defer models.QueuesMutex.RUnlock()

	var max *models.PCB
	if models.QueueExec.Size() == 0 {
		return nil
	}

	var maxRafagaRestante float32 = -1

	for i := 0; i < models.QueueExec.Size(); i++ {
		pcb, err := models.QueueExec.Get(i)
		if err != nil {
			continue
		}
		rafagaRestante := pcb.RafagaEstimada - pcb.RafagaReal
		if max == nil || rafagaRestante > maxRafagaRestante {
			max = pcb
			maxRafagaRestante = rafagaRestante
		}
	}
	return max
}
