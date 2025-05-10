package services

import (
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"log/slog"
	"sync"
)

var memoryLock sync.Mutex

func ReserveMemory(pid uint, size int, path string) error {
    if size > models.MemoryConfig.MemorySize {
        slog.Error("No hay suficiente memoria disponible")
    }

    // Intentar cargar las instrucciones
    err := GetInstructions(uint(pid), path, models.InstructionsMap)
    if err != nil {
        slog.Error("Error al cargar instrucciones", "error", err)
    }

    // Decrementar el espacio disponible en memoria
    models.MemoryConfig.MemorySize -= size

    // Se calcula la dirección base en principio va a ser continua, más adelante vamos a modificarla
	baseAddress := models.NextFreeAddress
	models.NextFreeAddress += size

	// Guardar PCB en la tabla de procesos
	models.ProcessTable[int(pid)] = models.Process{
		Pid:         int(pid),
		BaseAddress: baseAddress,
		Size:        size,
	}

	slog.Debug("PCB registrado", slog.Int("pid", int(pid)), slog.Int("base_address", baseAddress), slog.Int("size", size))

	return nil
}