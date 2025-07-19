package services

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
)

var (
	ErrProcessNotFound = errors.New("proceso no encontrado")
	ErrMemoryViolation = errors.New("violacion de memoria")
	ErrInvalidRead     = errors.New("lectura invalida")
)

// GeInstruction obtiene una instrucción específica del mapa cacheado.
func GeInstruction(pid uint, pc uint) (string, bool, error) {
	models.GlobalMemoryLock.RLock()
	instructions, exists := models.InstructionsMap[pid]
	models.GlobalMemoryLock.RUnlock()

	if !exists || pc >= uint(len(instructions)) {
		return "", false, errors.New("instruction not found")
	}
	IncrementMetric(pid, "fetch")
	instruction := instructions[pc]
	isLast := pc == uint(len(instructions))-1
	return instruction, isLast, nil
}

// GetInstructionsByName busca un script por nombre, lo lee y lo parsea.
func GetInstructionsByName(pid uint, scriptName string, instructionsMap map[uint][]string, scriptsPath string) error {
	path, err := FindScriptByName(scriptsPath, scriptName)
	if err != nil {
		return fmt.Errorf("no se encontró archivo para el nombre %s: %w", scriptName, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no se pudieron cargar las instrucciones desde el archivo %s: %w", path, err)
	}

	instructions := strings.Split(string(data), "\n")
	cleaned := make([]string, 0, len(instructions))
	for _, instr := range instructions {
		instr = strings.TrimSpace(instr)
		if instr != "" { // Evitar instrucciones vacías
			cleaned = append(cleaned, instr)
		}
	}
	instructionsMap[pid] = cleaned
	return nil
}

func FindScriptByName(dir string, scriptName string) (string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, file := range files {
		if !file.IsDir() && file.Name() == scriptName {
			return filepath.Join(dir, file.Name()), nil
		}
	}
	return "", fmt.Errorf("no se encontró archivo con nombre %s", scriptName)
}

// Read realiza una lectura en una dirección física de UserMemory.
func Read(pid uint, physicalAddress int, size int) ([]byte, error) {
	time.Sleep(time.Duration(models.MemoryConfig.MemoryDelay) * time.Millisecond)

	models.GlobalMemoryLock.Lock() // Usamos Lock porque vamos a modificar el bit de uso
	defer models.GlobalMemoryLock.Unlock()

	if _, ok := models.ProcessTable[pid]; !ok {
		return nil, ErrProcessNotFound
	}
	if size <= 0 {
		return nil, ErrInvalidRead
	}
	if physicalAddress < 0 || physicalAddress+size > len(models.UserMemory) {
		return nil, ErrMemoryViolation
	}

	data := make([]byte, size)
	copy(data, models.UserMemory[physicalAddress:physicalAddress+size])

	updatePageBit(pid, physicalAddress, "use")
	IncrementMetric(pid, "reads")

	return data, nil
}

// WriteToMemory realiza una escritura en una dirección física de UserMemory.
func WriteToMemory(pid uint, physicalAddress int, data []byte) error {
	time.Sleep(time.Duration(models.MemoryConfig.MemoryDelay) * time.Millisecond)

	models.GlobalMemoryLock.Lock()
	defer models.GlobalMemoryLock.Unlock()

	if _, ok := models.ProcessTable[pid]; !ok {
		return ErrProcessNotFound
	}
	if physicalAddress < 0 || physicalAddress+len(data) > len(models.UserMemory) {
		return ErrMemoryViolation
	}

	copy(models.UserMemory[physicalAddress:], data)

	updatePageBit(pid, physicalAddress, "use")
	updatePageBit(pid, physicalAddress, "modified")
	IncrementMetric(pid, "writes")

	return nil
}

// updatePageBit (interno, sin lock) actualiza los bits de una entrada de página.
func updatePageBit(pid uint, physicalAddress int, bit string) {
	pageNumber := physicalAddress / models.MemoryConfig.PageSize

	// No necesitamos llamar a FindPageEntry que aplica retardos, podemos navegar manualmente.
	root := models.PageTables[pid]
	if root == nil {
		return
	}
	indices := getPageIndices(pageNumber, models.MemoryConfig.NumberOfLevels, models.MemoryConfig.EntriesPerPage)
	current := root
	for i := 0; i < len(indices); i++ {
		next, exists := current.SubTables[indices[i]]
		if !exists {
			return
		}
		if next.IsLeaf {
			if next.Entry != nil {
				switch bit {
				case "use":
					next.Entry.Use = true
				case "modified":
					next.Entry.Modified = true
				}
			}
			return
		}
		current = next
	}
}

// IncrementMetric actualiza las métricas de un proceso de forma segura.
func IncrementMetric(pid uint, metric string) {
	models.GlobalMemoryLock.Lock()
	defer models.GlobalMemoryLock.Unlock()

	if m, ok := models.ProcessMetrics[pid]; ok {
		switch metric {
		case "reads":
			m.Reads++
		case "writes":
			m.Writes++
		case "swap_out":
			m.SwapsOut++
		case "swap_in":
			m.SwapsIn++
		case "page_table":
			m.PageTableAccesses++
		case "fetch":
			m.InstructionFetches++
		}
	}
}
