package services

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

var (
	tlb          []models.TLBEntry
	tlbMaxSize   int
	tlbAlgorithm string
	tlbMutex     sync.Mutex
)

func InitTLB() {
	tlbMaxSize = models.CpuConfig.TlbEntries
	tlbAlgorithm = models.CpuConfig.TlbReplacement
	if tlbMaxSize > 0 {
		tlb = make([]models.TLBEntry, 0, tlbMaxSize)
		slog.Debug("TLB inicializada", "entradas", tlbMaxSize, "algoritmo", tlbAlgorithm)
	} else {
		slog.Debug("TLB deshabilitada.")
	}
}

func RequestMemoryConfig() error {
	resp, err := client.DoRequest(models.CpuConfig.PortMemory, models.CpuConfig.IpMemory, "GET", "config/memoria")
	if err != nil {
		slog.Error("Error solicitando configuración de Memoria", "error", err)
		return err
	}
	defer resp.Body.Close()
	var config models.MemoryConfig
	if err := json.NewDecoder(resp.Body).Decode(&config); err != nil {
		slog.Error("Error decodificando configuración de Memoria", "error", err)
		return err
	}
	models.MemConfig = &config
	slog.Debug("MemConfig cargada", slog.Any("config", models.MemConfig))
	return nil
}

func TranslateAddress(pid uint, logicalAddress int) int {
	pageSize := models.MemConfig.PageSize
	pageNumber := logicalAddress / pageSize
	offset := logicalAddress % pageSize

	// Si la TLB está deshabilitada, vamos directo a memoria
	if tlbMaxSize <= 0 {
		frame := RequestMemoryFrame(pid, pageNumber)
		if frame == -1 {
			return -1 // Violación de segmento
		}
		slog.Info(fmt.Sprintf("PID: %d - OBTENER MARCO - Página: %d - Marco: %d", pid, pageNumber, frame))
		return frame*pageSize + offset
	}

	// Lógica de TLB
	tlbMutex.Lock()
	defer tlbMutex.Unlock()

	if frame, ok := searchTLB(pid, pageNumber); ok {
		slog.Info(fmt.Sprintf("PID: <%d> - TLB HIT - Pagina: <%d>", pid, pageNumber))
		slog.Info(fmt.Sprintf("PID: <%d> - OBTENER MARCO - Página: <%d> - Marco: <%d>", pid, pageNumber, frame))
		return frame*pageSize + offset
	}

	slog.Info(fmt.Sprintf("PID: <%d> - TLB MISS - Página: <%d>", pid, pageNumber))
	frame := RequestMemoryFrame(pid, pageNumber)
	if frame == -1 {
		return -1
	}

	insertTLB(pid, pageNumber, frame)
	slog.Info(fmt.Sprintf("PID: <%d> - OBTENER MARCO - Página: <%d> - Marco: <%d>", pid, pageNumber, frame))
	return frame*pageSize + offset
}

// searchTLB asume que el lock ya fue tomado
func searchTLB(pid uint, pagina int) (int, bool) {
	for i := range tlb {
		if tlb[i].PID == pid && tlb[i].PageNumber == pagina {
			if tlbAlgorithm == "LRU" {
				tlb[i].LastUsed = time.Now().UnixNano()
			}
			return tlb[i].FrameNumber, true
		}
	}
	return 0, false
}

// insertTLB asume que el lock ya fue tomado
func insertTLB(pid uint, pagina int, frame int) {
	entry := models.TLBEntry{
		PID:         pid,
		PageNumber:  pagina,
		FrameNumber: frame,
		LastUsed:    time.Now().UnixNano(),
	}

	if len(tlb) < tlbMaxSize {
		tlb = append(tlb, entry)
		return
	}

	victimIndex := 0
	if tlbAlgorithm == "LRU" {
		minUsage := tlb[0].LastUsed
		for i, e := range tlb {
			if e.LastUsed < minUsage {
				minUsage = e.LastUsed
				victimIndex = i
			}
		}
	} else { // FIFO, reemplaza la entrada más antigua (índice 0)
		victimIndex = 0
	}

	// Elimina la víctima y añade la nueva entrada al final para mantener el orden FIFO
	tlb = append(tlb[:victimIndex], tlb[victimIndex+1:]...)
	tlb = append(tlb, entry)
}

func RequestMemoryFrame(pid uint, pageNumber int) int {
	type Request struct {
		PID        uint `json:"pid"`
		PageNumber int  `json:"pageNumber"`
	}
	reqBody := Request{PID: pid, PageNumber: pageNumber}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		slog.Error("Error serializando JSON para Memoria por frame", "error", err)
		return -1
	}

	resp, err := client.DoRequest(models.CpuConfig.PortMemory, models.CpuConfig.IpMemory, "POST", "memoria/buscarFrame", jsonBody)
	if err != nil || resp.StatusCode != http.StatusOK {
		slog.Error("Error al hacer request a Memoria por frame", "error", err)
		return -1
	}
	defer resp.Body.Close()

	var decoded struct {
		Frame int `json:"frame"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		slog.Error("Error decodificando respuesta de Memoria", "error", err)
		return -1
	}
	return decoded.Frame
}

func RemoveTLBEntriesByPID(pid uint) {
	if tlbMaxSize <= 0 {
		return
	}
	tlbMutex.Lock()
	defer tlbMutex.Unlock()

	newTlb := make([]models.TLBEntry, 0, tlbMaxSize)
	for _, entry := range tlb {
		if entry.PID != pid {
			newTlb = append(newTlb, entry)
		}
	}
	tlb = newTlb
	slog.Debug("Entradas de TLB eliminadas para el proceso", "pid", pid)
}
