package services

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
)

// PutProcessInSwap mueve todas las páginas de un proceso de la memoria principal al archivo de SWAP.
func PutProcessInSwap(pid uint) error {
	// Aplicar retardo de SWAP al inicio de la operación.
	time.Sleep(time.Duration(models.MemoryConfig.SwapDelay) * time.Millisecond)

	models.GlobalMemoryLock.Lock() // Bloqueo de escritura, ya que modificaremos múltiples estructuras.
	defer models.GlobalMemoryLock.Unlock()

	// Validar que el proceso exista en memoria.
	processFrames, exists := models.ProcessFramesTable[pid]
	if !exists {
		return fmt.Errorf("proceso PID %d no encontrado en tabla de frames para swapear", pid)
	}

	slog.Debug("Iniciando suspensión de proceso", "PID", pid)

	// Abrir (o crear) el archivo swapfile.bin en modo lectura/escritura.
	file, err := os.OpenFile(models.MemoryConfig.SwapFilePath, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return fmt.Errorf("no se pudo abrir swapfile: %w", err)
	}
	defer file.Close()

	// Mover el cursor al final del archivo para escribir.
	offset, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("error posicionando el cursor al final de swapfile: %w", err)
	}

	var totalSize int64 = 0
	frameSize := int64(models.MemoryConfig.PageSize)

	// Escribir el contenido de cada frame en el archivo de SWAP y liberarlo.
	for _, frameIndex := range processFrames.Frames {
		start := int64(frameIndex) * frameSize
		end := start + frameSize
		if end > int64(len(models.UserMemory)) {
			slog.Error("Límites de frame exceden UserMemory durante swap-out", "frame", frameIndex)
			continue // Opcional: Omitir frame inválido en lugar de fallar.
		}

		data := models.UserMemory[start:end]
		n, err := file.Write(data)
		if err != nil {
			return fmt.Errorf("error escribiendo frame %d en swapfile: %w", frameIndex, err)
		}
		totalSize += int64(n)

		// Marcar el frame como libre.
		models.FreeFrames[frameIndex] = true
	}

	// Registrar la ubicación del proceso en la tabla de SWAP.
	models.ProcessSwapTable[pid] = models.SwapEntry{
		Offset: offset,
		Size:   totalSize,
	}
	IncrementMetric(pid, "swap_out")

	// Eliminar la entrada de la tabla de frames, ya que no ocupa marcos en memoria.
	delete(models.ProcessFramesTable, pid)

	slog.Debug(fmt.Sprintf("Proceso PID %d movido a swap. Offset: %d, Tamaño: %d", pid, offset, totalSize))
	return nil
}

// RemoveProcessInSwap trae un proceso del archivo de SWAP de vuelta a la memoria principal.
func RemoveProcessInSwap(pid uint) error {
	time.Sleep(time.Duration(models.MemoryConfig.SwapDelay) * time.Millisecond)

	models.GlobalMemoryLock.Lock() // Lock de escritura para modificar el estado de la memoria.
	defer models.GlobalMemoryLock.Unlock()

	swapEntry, exists := models.ProcessSwapTable[pid]
	if !exists {
		return fmt.Errorf("el proceso con PID %d no se encuentra en SWAP", pid)
	}

	// 1. Verificar si hay suficientes frames libres para traer el proceso de vuelta.
	frameSize := int64(models.MemoryConfig.PageSize)
	framesNeeded := int(swapEntry.Size / frameSize)

	freeFramesIndices := []int{}
	for idx, free := range models.FreeFrames {
		if free {
			freeFramesIndices = append(freeFramesIndices, idx)
			if len(freeFramesIndices) == framesNeeded {
				break
			}
		}
	}
	if len(freeFramesIndices) < framesNeeded {
		return fmt.Errorf("no hay suficientes frames libres para des-suspender el proceso PID %d", pid)
	}

	// 2. Leer los datos desde el archivo de SWAP.
	file, err := os.Open(models.MemoryConfig.SwapFilePath)
	if err != nil {
		return fmt.Errorf("no se pudo abrir el archivo de swap: %w", err)
	}
	defer file.Close()

	if _, err := file.Seek(swapEntry.Offset, io.SeekStart); err != nil {
		return fmt.Errorf("error al posicionarse en el offset %d del archivo swap: %w", swapEntry.Offset, err)
	}

	processData := make([]byte, swapEntry.Size)
	if _, err := io.ReadFull(file, processData); err != nil {
		return fmt.Errorf("error al leer contenido del proceso desde SWAP: %w", err)
	}

	// 3. Escribir los datos en los frames libres y marcarlos como ocupados.
	for i, frameIdx := range freeFramesIndices {
		start := frameIdx * models.MemoryConfig.PageSize
		end := start + models.MemoryConfig.PageSize
		copy(models.UserMemory[start:end], processData[i*models.MemoryConfig.PageSize:(i+1)*models.MemoryConfig.PageSize])
		models.FreeFrames[frameIdx] = false
	}

	// 4. Actualizar las tablas de estado.
	models.ProcessFramesTable[pid] = &models.ProcessFrames{
		PID:    pid,
		Frames: freeFramesIndices,
	}
	delete(models.ProcessSwapTable, pid)
	IncrementMetric(pid, "swap_in")

	slog.Debug(fmt.Sprintf("Proceso PID %d removido de swap y cargado en UserMemory", pid))
	return nil
}
