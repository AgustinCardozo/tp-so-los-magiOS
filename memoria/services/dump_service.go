package services

import (
	"fmt"
	"log/slog"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
)

func ExecuteDumpMemory(pid uint, size int) error {
	slog.Info(fmt.Sprintf("## PID: %d - Memory Dump solicitado", pid))
	dumpName := helpers.GetDumpName(pid)
	dumpFilePath := models.MemoryConfig.DumpPath + dumpName

	file, err := helpers.CreateFile(dumpFilePath, size)
	if err != nil {
		return fmt.Errorf("error al crear archivo de dump: %w", err)
	}
	defer file.Close()

	models.GlobalMemoryLock.RLock() // Lock de solo lectura para leer el contenido de la memoria.
	defer models.GlobalMemoryLock.RUnlock()

	processFrames, ok := models.ProcessFramesTable[pid]
	if !ok {
		return fmt.Errorf("no se encontraron frames para el proceso %d en el dump", pid)
	}

	dumpData := make([]byte, 0, size)
	pageSize := models.MemoryConfig.PageSize

	// Ordenar los frames por número de página implícito (orden en el slice)
	// para que el dump sea coherente.
	for _, frameIndex := range processFrames.Frames {
		frameStart := frameIndex * pageSize
		frameEnd := frameStart + pageSize
		if frameEnd > len(models.UserMemory) {
			slog.Warn("Frame fuera de rango durante dump", "pid", pid, "frame", frameIndex)
			dumpData = append(dumpData, make([]byte, pageSize)...) // Añadir bytes vacíos
			continue
		}
		dumpData = append(dumpData, models.UserMemory[frameStart:frameEnd]...)
	}

	// Escribir solo hasta el tamaño real del proceso.
	if _, err := file.Write(dumpData[:size]); err != nil {
		return fmt.Errorf("fallo al escribir datos al archivo de dump: %w", err)
	}

	slog.Debug(fmt.Sprintf("Memory Dump completado para PID %d. Archivo: %s", pid, dumpFilePath))
	return nil
}
