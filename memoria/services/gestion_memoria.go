package services

import (
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
)

// ReserveMemory valida si hay espacio, y si lo hay, crea todas las estructuras necesarias para un nuevo proceso.
func ReserveMemory(pid uint, size int, path string) error {
	if size < 0 {
		return fmt.Errorf("el tamaño del proceso debe ser mayor a 0 (PID %d)", pid)
	}

	pageSize := models.MemoryConfig.PageSize
	pageCount := int(math.Ceil(float64(size) / float64(pageSize)))

	models.GlobalMemoryLock.Lock() // Lock de escritura para toda la operación de creación.
	defer models.GlobalMemoryLock.Unlock()

	// 1. Verificar si hay suficientes frames libres.
	freeFramesCount := 0
	for _, free := range models.FreeFrames {
		if free {
			freeFramesCount++
		}
	}
	if freeFramesCount < pageCount {
		return fmt.Errorf("no hay suficientes frames libres para el proceso PID %d", pid)
	}

	// 2. Cargar instrucciones (esto no necesita lock, es sobre un mapa local al proceso).
	if err := GetInstructionsByName(pid, path, models.InstructionsMap, models.MemoryConfig.ScriptsPath); err != nil {
		return fmt.Errorf("falló la carga de instrucciones para el PID %d: %w", pid, err)
	}

	// 3. Inicializar tabla de páginas.
	if err := initializePageTables(pid); err != nil {
		return fmt.Errorf("falló la creación de estructuras administrativas para el PID %d: %w", pid, err)
	}

	// 4. Asignar frames y mapearlos.
	assignedFrames := make([]int, 0, pageCount)
	for i := 0; i < pageCount; i++ {
		frame := allocateFrame() // Versión interna sin lock
		if frame == -1 {
			// Rollback: si falla la asignación, liberar todo lo que se hizo.
			releaseFrames(pid, assignedFrames)
			return fmt.Errorf("falló la asignación de frames para PID %d", pid)
		}
		assignedFrames = append(assignedFrames, frame)

		if err := mapPageToFrame(pid, i, frame); err != nil {
			releaseFrames(pid, assignedFrames)
			return fmt.Errorf("falló el mapeo de páginas para PID %d: %w", pid, err)
		}
	}

	// 5. Crear la entrada final en la tabla de procesos.
	newProcess(pid, size, pageCount, assignedFrames)
	slog.Debug("Proceso creado y memoria reservada exitosamente", "pid", pid, "pages", pageCount)
	return nil
}

// newProcess (interno, sin lock) crea la entrada del proceso en las tablas correspondientes.
func newProcess(pid uint, size int, pageCount int, assignedFrames []int) {
	pages := make([]models.PageEntry, pageCount)
	for i := 0; i < pageCount; i++ {
		pages[i] = models.PageEntry{Frame: assignedFrames[i], Presence: true}
	}
	models.ProcessTable[pid] = &models.Process{
		Pid:     pid,
		Size:    size,
		Pages:   pages,
		Metrics: &models.Metrics{},
	}
	models.ProcessMetrics[pid] = &models.Metrics{}
	models.ProcessFramesTable[pid] = &models.ProcessFrames{
		PID:    pid,
		Frames: assignedFrames,
	}
}

// releaseFrames (interno, sin lock) hace rollback de la creación de un proceso.
func releaseFrames(pid uint, frames []int) {
	for _, f := range frames {
		models.FreeFrames[f] = true
	}
	delete(models.PageTables, pid)
	delete(models.InstructionsMap, pid)
	delete(models.ProcessFramesTable, pid)
	delete(models.ProcessTable, pid)
	delete(models.ProcessMetrics, pid)
	slog.Warn("Rollback de creación de proceso ejecutado", "pid", pid)
}

// initializePageTables (interno, sin lock) crea la raíz de la tabla de páginas.
func initializePageTables(pid uint) error {
	if _, exists := models.PageTables[pid]; exists {
		return fmt.Errorf("ya existe una tabla de páginas para el PID %d", pid)
	}
	models.PageTables[pid] = &models.PageTableLevel{
		IsLeaf:    false,
		SubTables: make(map[int]*models.PageTableLevel),
	}
	return nil
}

// mapPageToFrame (interno, sin lock) crea la ruta en la tabla de páginas hasta el marco.
func mapPageToFrame(pid uint, pageNumber int, frame int) error {
	numLevels := models.MemoryConfig.NumberOfLevels
	entriesPerLevel := models.MemoryConfig.EntriesPerPage
	indices := getPageIndices(pageNumber, numLevels, entriesPerLevel)

	current := models.PageTables[pid]
	for level := 0; level < numLevels-1; level++ {
		idx := indices[level]
		if _, exists := current.SubTables[idx]; !exists {
			current.SubTables[idx] = &models.PageTableLevel{
				IsLeaf:    false,
				SubTables: make(map[int]*models.PageTableLevel),
			}
		}
		current = current.SubTables[idx]
	}

	lastIdx := indices[numLevels-1]
	current.SubTables[lastIdx] = &models.PageTableLevel{
		IsLeaf: true,
		Entry: &models.PageEntry{
			Frame:    frame,
			Presence: true,
		},
	}
	slog.Debug("Página mapeada a frame", "pid", pid, "page", pageNumber, "frame", frame)
	return nil
}

// FindPageEntry navega la tabla de páginas para encontrar la entrada de una página.
// ¡AQUÍ SE APLICA EL RETARDO POR NIVEL!
func FindPageEntry(pid uint, pageNumber int) (*models.PageEntry, error) {
	models.GlobalMemoryLock.RLock()
	defer models.GlobalMemoryLock.RUnlock()

	root, exists := models.PageTables[pid]
	if !exists {
		return nil, fmt.Errorf("tabla de páginas para PID %d no encontrada", pid)
	}

	indices := getPageIndices(pageNumber, models.MemoryConfig.NumberOfLevels, models.MemoryConfig.EntriesPerPage)
	currentLevel := root

	for i, index := range indices {
		// Aplicar retardo por cada acceso a un nivel de la tabla.
		time.Sleep(time.Duration(models.MemoryConfig.MemoryDelay) * time.Millisecond)
		IncrementMetric(pid, "page_table")

		nextLevel, exists := currentLevel.SubTables[index]
		if !exists {
			return nil, fmt.Errorf("violación de memoria: acceso inválido en nivel %d", i+1)
		}

		if nextLevel.IsLeaf {
			if nextLevel.Entry != nil && nextLevel.Entry.Presence {
				return nextLevel.Entry, nil
			}
			return nil, fmt.Errorf("page fault: página no presente en memoria")
		}
		currentLevel = nextLevel
	}
	return nil, fmt.Errorf("lógica de tabla de páginas inconsistente")
}

// allocateFrame (interno, sin lock) busca y marca un frame como ocupado.
func allocateFrame() int {
	for i, free := range models.FreeFrames {
		if free {
			models.FreeFrames[i] = false
			return i
		}
	}
	return -1 // No hay frames libres
}

// getPageIndices calcula los índices para cada nivel de la tabla de páginas.
func getPageIndices(pageNumber int, levels int, entriesPerLevel int) []int {
	indices := make([]int, levels)
	tempPageNumber := pageNumber
	for i := 0; i < levels; i++ {
		power := levels - 1 - i
		divisor := int(math.Pow(float64(entriesPerLevel), float64(power)))
		index := tempPageNumber / divisor
		indices[i] = index
		tempPageNumber %= divisor
	}
	return indices
}

// SearchFrame es una función de alto nivel para obtener el marco de una página.
func SearchFrame(pid uint, pageNumber int) int {
	entry, err := FindPageEntry(pid, pageNumber)
	if err != nil {
		slog.Warn("No se pudo encontrar el frame", "pid", pid, "page", pageNumber, "error", err)
		return -1
	}
	return entry.Frame
}

// GetFrameFromPage es una utilidad similar a SearchFrame.
func GetFrameFromPage(pid uint, pageNumber int) (int, error) {
	entry, err := FindPageEntry(pid, pageNumber)
	if err != nil {
		return -1, err
	}
	return entry.Frame, nil
}

// GetPageContent lee y devuelve el contenido completo de una página/marco.
func GetPageContent(pid uint, pageNum int) ([]byte, error) {
	entry, err := FindPageEntry(pid, pageNum)
	if err != nil {
		return nil, err
	}
	if !entry.Presence {
		return nil, fmt.Errorf("page fault")
	}

	// El retardo de acceso a memoria ya se aplicó en FindPageEntry.
	// Ahora aplicamos el retardo de lectura del espacio de usuario.
	time.Sleep(time.Duration(models.MemoryConfig.MemoryDelay) * time.Millisecond)

	models.GlobalMemoryLock.RLock()
	defer models.GlobalMemoryLock.RUnlock()

	frameStart := entry.Frame * models.MemoryConfig.PageSize
	frameEnd := frameStart + models.MemoryConfig.PageSize

	if frameEnd > len(models.UserMemory) {
		return nil, ErrMemoryViolation
	}

	content := make([]byte, models.MemoryConfig.PageSize)
	copy(content, models.UserMemory[frameStart:frameEnd])

	entry.Use = true // Marcar como usada
	IncrementMetric(pid, "reads")

	return content, nil
}
