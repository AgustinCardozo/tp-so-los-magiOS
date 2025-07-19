package services

import (
	"fmt"
	"log/slog"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
)

// ClearMemoryProcess libera todos los recursos de memoria de un proceso específico de forma atómica.
func ClearMemoryProcess(pid uint) error {
	models.GlobalMemoryLock.Lock() // Lock de escritura para toda la operación de limpieza.
	defer models.GlobalMemoryLock.Unlock()

	process, exists := models.ProcessTable[pid]
	if !exists {
		// Si el proceso no existe, no hay nada que hacer.
		return fmt.Errorf("proceso PID %d no existe para ser eliminado", pid)
	}

	// Si el proceso está en SWAP, eliminamos su entrada.
	// No es necesario leerlo del archivo, solo limpiar su registro.
	if _, inSwap := models.ProcessSwapTable[pid]; inSwap {
		delete(models.ProcessSwapTable, pid)
		slog.Debug("Entrada de SWAP eliminada para proceso", "pid", pid)
	}

	// Liberar todos los frames asignados al proceso que están en memoria principal.
	if framesEntry, ok := models.ProcessFramesTable[pid]; ok {
		for _, frameIndex := range framesEntry.Frames {
			if frameIndex >= 0 && frameIndex < len(models.FreeFrames) {
				models.FreeFrames[frameIndex] = true
			}
		}
	}

	// Limpiar todas las tablas y mapas asociados al PID.
	delete(models.PageTables, pid)
	delete(models.InstructionsMap, pid)
	delete(models.ProcessTable, pid)
	delete(models.ProcessFramesTable, pid)

	metrics := models.ProcessMetrics[pid]
	delete(models.ProcessMetrics, pid)

	// Log obligatorio con las métricas.
	if metrics != nil {
		slog.Info(fmt.Sprintf("## PID: <%d> - Proceso Destruido - Métricas - Acc.T.Pag: <%d>; Inst.Sol.: <%d>; SWAP_OUT: <%d>; SWAP_IN: <%d>; Lec.Mem.: <%d>; Esc.Mem.: <%d>",
			pid, metrics.PageTableAccesses, metrics.InstructionFetches, metrics.SwapsOut, metrics.SwapsIn, metrics.Reads, metrics.Writes))
	}

	slog.Debug("Proceso finalizado y recursos liberados correctamente", "pid", pid, "paginas", len(process.Pages))
	return nil
}
