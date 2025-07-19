package services

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

// PageCache representa la caché de páginas de la CPU.
type PageCache struct {
	Entries      []models.CacheEntry // Slice de punteros a entradas de caché para permitir nil
	MaxEntries   int                 // Cantidad máxima de entradas
	Algorithm    string              // Algoritmo de reemplazo (CLOCK o CLOCK-M)
	ClockPointer int                 // Puntero para el algoritmo CLOCK/CLOCK-M
	Mutex        sync.Mutex          // Mutex para control de concurrencia
	PageMap      map[string]int      // Mapa para búsqueda rápida: "PID-PageNumber" -> Índice en Entries
}

var Cache *PageCache

func InitCache() {
	Cache = SetupCache()
	if Cache == nil {
		slog.Error("Cache not initialized")
		panic("Cache not initialized")
	}
}

func SetupCache() *PageCache {
	maxEntries := models.CpuConfig.CacheEntries
	if maxEntries < 0 {
		maxEntries = 0
	}

	cache := &PageCache{
		Entries:      make([]models.CacheEntry, 0, maxEntries),
		MaxEntries:   maxEntries,
		Algorithm:    models.CpuConfig.CacheReplacement,
		ClockPointer: 0,
		PageMap:      make(map[string]int),
	}

	slog.Debug(fmt.Sprintf("Caché de páginas inicializada. MaxEntries: %d, Algoritmo: %s", cache.MaxEntries, cache.Algorithm))
	return cache
}

func IsEnabled() bool {
	return Cache.MaxEntries > 0
}

func getEntryKey(pid uint, pageNumber int) string {
	return fmt.Sprintf("%d-%d", pid, pageNumber)
}

func (cache *PageCache) Get(pid uint, page int) ([]byte, bool) {
	if !IsEnabled() {
		return nil, false
	}
	time.Sleep(time.Duration(models.CpuConfig.CacheDelay) * time.Millisecond)

	cache.Mutex.Lock()
	defer cache.Mutex.Unlock()

	key := getEntryKey(pid, page)
	index, found := cache.PageMap[key]
	if !found {
		slog.Info(fmt.Sprintf("PID: <%d> - Cache Miss - Pagina: <%d>", pid, page))
		return nil, false
	}

	cache.Entries[index].UseBit = true
	slog.Info(fmt.Sprintf("PID: %d - Cache Hit - Pagina: %d", pid, page))
	return cache.Entries[index].Content, true
}

func (cache *PageCache) Put(pid uint, pageNumber int, frameAsignado int, content []byte) {
	if !IsEnabled() {
		return
	}
	time.Sleep(time.Duration(models.CpuConfig.CacheDelay) * time.Millisecond)

	cache.Mutex.Lock()
	defer cache.Mutex.Unlock()

	key := getEntryKey(pid, pageNumber)

	if index, found := cache.PageMap[key]; found {
		cache.Entries[index].Content = content
		cache.Entries[index].ModifiedBit = true
		cache.Entries[index].UseBit = true
		slog.Debug(fmt.Sprintf("Cache Update: PID %d, Page %d en slot %d.", pid, pageNumber, index))
		return
	}

	if len(cache.Entries) >= cache.MaxEntries {
		cache.replaceVictim(pid, pageNumber, frameAsignado, content)
		return
	}

	newCacheEntry := models.CacheEntry{
		PID:         pid,
		PageNumber:  pageNumber,
		Content:     content,
		Frame:       frameAsignado,
		ModifiedBit: false, // Una página recién cargada no está modificada
		UseBit:      true,
	}
	cache.Entries = append(cache.Entries, newCacheEntry)
	index := len(cache.Entries) - 1
	cache.PageMap[key] = index
	slog.Info(fmt.Sprintf("PID: %d - Cache Add - Pagina: %d", pid, pageNumber))
	slog.Debug(fmt.Sprintf("Cache Add: PID %d, Page %d en nuevo slot %d. Total: %d/%d", pid, pageNumber, index, len(cache.Entries), cache.MaxEntries))
}

func (cache *PageCache) replaceVictim(newPID uint, newPage int, newFrame int, newContent []byte) {
	slog.Debug(fmt.Sprintf("Caché llena. Aplicando algoritmo de reemplazo: %s", cache.Algorithm))
	var victimIndex int
	switch cache.Algorithm {
	case "CLOCK":
		victimIndex = cache.findVictimIndexClock()
	case "CLOCK-M":
		victimIndex = cache.findVictimIndexClockM()
	default:
		slog.Warn("Algoritmo de reemplazo de caché desconocido, usando puntero actual.")
		victimIndex = cache.ClockPointer
	}

	victim := cache.Entries[victimIndex]
	slog.Debug(fmt.Sprintf("Víctima seleccionada (slot %d): PID %d, Page %d (U=%t, M=%t)", victimIndex, victim.PID, victim.PageNumber, victim.UseBit, victim.ModifiedBit))

	if victim.ModifiedBit {
		slog.Debug(fmt.Sprintf("Víctima (PID %d, Page %d) modificada. Escribiendo a Memoria Principal.", victim.PID, victim.PageNumber))
		writeToMemory(victim.PID, victim.Frame, victim.Content)
	}

	delete(cache.PageMap, getEntryKey(victim.PID, victim.PageNumber))

	cache.Entries[victimIndex] = models.CacheEntry{
		PID:         newPID,
		PageNumber:  newPage,
		Content:     newContent,
		Frame:       newFrame,
		ModifiedBit: false,
		UseBit:      true,
	}

	cache.PageMap[getEntryKey(newPID, newPage)] = victimIndex
	slog.Info(fmt.Sprintf("PID: %d - Cache Replace - Pagina: %d", newPID, newPage))
	slog.Debug(fmt.Sprintf("Nueva página (PID %d, Page %d) cargada en slot %d de caché.", newPID, newPage, victimIndex))

	cache.advancePointer()
}

func (cache *PageCache) findVictimIndexClock() int {
	for {
		entry := &cache.Entries[cache.ClockPointer]
		if !entry.UseBit {
			return cache.ClockPointer
		}
		entry.UseBit = false
		cache.advancePointer()
	}
}

func (cache *PageCache) findVictimIndexClockM() int {
	// Primera pasada: buscar (U=0, M=0)
	for i := 0; i < 2*cache.MaxEntries; i++ {
		entry := &cache.Entries[cache.ClockPointer]
		if !entry.UseBit && !entry.ModifiedBit {
			return cache.ClockPointer
		}
		cache.advancePointer()
	}

	// Segunda pasada: buscar (U=0, M=1), poniendo U=0
	for i := 0; i < 2*cache.MaxEntries; i++ {
		entry := &cache.Entries[cache.ClockPointer]
		if !entry.UseBit && entry.ModifiedBit {
			return cache.ClockPointer
		}
		entry.UseBit = false
		cache.advancePointer()
	}

	// Si todo falla, devuelve el puntero actual
	return cache.ClockPointer
}

func (cache *PageCache) advancePointer() {
	cache.ClockPointer = (cache.ClockPointer + 1) % cache.MaxEntries
}

// RemoveProcessFromCache escribe las páginas modificadas a memoria y luego limpia las entradas del proceso.
func (cache *PageCache) RemoveProcessFromCache(pid uint) {
	if !IsEnabled() {
		return
	}
	cache.Mutex.Lock()
	defer cache.Mutex.Unlock()

	slog.Debug(fmt.Sprintf("Desalojando páginas del Proceso %d de la caché.", pid))

	newEntries := make([]models.CacheEntry, 0, cache.MaxEntries)
	newMap := make(map[string]int)

	for _, entry := range cache.Entries {
		if entry.PID == pid {
			if entry.ModifiedBit {
				slog.Debug(fmt.Sprintf("Página %d (Proceso %d) modificada. Escribiendo a Memoria.", entry.PageNumber, pid))
				writeToMemory(pid, entry.Frame, entry.Content)
			}
		} else {
			newEntries = append(newEntries, entry)
			key := getEntryKey(entry.PID, entry.PageNumber)
			newMap[key] = len(newEntries) - 1
		}
	}

	cache.Entries = newEntries
	cache.PageMap = newMap
	if len(cache.Entries) > 0 {
		cache.ClockPointer = cache.ClockPointer % len(cache.Entries)
	} else {
		cache.ClockPointer = 0
	}

	slog.Debug(fmt.Sprintf("Páginas del Proceso %d desalojadas. Entradas restantes en caché: %d", pid, len(cache.Entries)))
}

func writeToMemory(pid uint, frame int, content []byte) {
	physicalAddress := frame * models.MemConfig.PageSize
	writeReq := models.WriteRequest{
		Pid:             pid,
		PhysicalAddress: physicalAddress,
		Data:            content,
	}

	body, err := json.Marshal(writeReq)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al serializar WriteRequest para PID %d: %v", pid, err))
		return
	}

	_, err = client.DoRequest(models.CpuConfig.PortMemory, models.CpuConfig.IpMemory, "POST", "memoria/write", body)
	if err != nil {
		slog.Error(fmt.Sprintf("Fallo la escritura en Memoria para PID %d: %v", pid, err))
		return
	}
	slog.Info(fmt.Sprintf("PID: %d - Memory Update - Página: %d - Frame: %d", pid, physicalAddress/models.MemConfig.PageSize, frame))
}
