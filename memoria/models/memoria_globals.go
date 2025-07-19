package models

import "sync"

// GlobalMemoryLock es el único mutex para proteger TODAS las estructuras de datos compartidas en la memoria.
// Se usa un RWMutex para permitir lecturas concurrentes y escrituras exclusivas, mejorando el rendimiento.
var GlobalMemoryLock sync.RWMutex

type Config struct {
	PortMemory     int    `json:"port_memory"`
	IpMemory       string `json:"ip_memory"`
	MemorySize     int    `json:"memory_size"`
	PageSize       int    `json:"page_size"`
	EntriesPerPage int    `json:"entries_per_page"`
	NumberOfLevels int    `json:"number_of_levels"`
	MemoryDelay    int    `json:"memory_delay"`
	SwapFilePath   string `json:"swapfile_path"`
	SwapDelay      int    `json:"swap_delay"`
	LogLevel       string `json:"log_level"`
	DumpPath       string `json:"dump_path"`
	ScriptsPath    string `json:"scripts_path"`
}

var MemoryConfig *Config

// UserMemory es el espacio contiguo que simula la memoria principal.
var UserMemory []byte

// FreeFrames es un bitmap para rastrear los marcos libres. true = libre, false = ocupado.
var FreeFrames []bool

// InstructionsMap almacena las instrucciones de los procesos cacheadas.
var InstructionsMap map[uint][]string

// Estructuras para la Paginación Multinivel
type PageEntry struct {
	Frame    int
	Presence bool
	Use      bool
	Modified bool
}

type PageTableLevel struct {
	IsLeaf    bool
	SubTables map[int]*PageTableLevel
	Entry     *PageEntry
}

// PageTables mapea un PID a la raíz de su tabla de páginas de primer nivel.
var PageTables = make(map[uint]*PageTableLevel)

// Estructuras para la Gestión de Procesos
type Process struct {
	Pid     uint
	Size    int
	Pages   []PageEntry // Esto es una representación simplificada, la verdad está en PageTables.
	Metrics *Metrics
}

// ProcessTable mapea un PID a la información de su proceso.
var ProcessTable = make(map[uint]*Process)

type ProcessFrames struct {
	PID    uint
	Frames []int
}

// ProcessFramesTable mapea un PID a la lista de marcos que ocupa en memoria principal.
var ProcessFramesTable = make(map[uint]*ProcessFrames)

// Estructuras para SWAP
type SwapEntry struct {
	Offset int64 // Dónde empieza en el archivo swapfile.bin
	Size   int64 // Cuántos bytes ocupa
}

// ProcessSwapTable mapea un PID a su ubicación en el archivo de SWAP.
var ProcessSwapTable = make(map[uint]SwapEntry)

// Estructuras para Métricas
type Metrics struct {
	PageTableAccesses  int
	InstructionFetches int
	SwapsOut           int
	SwapsIn            int
	Reads              int
	Writes             int
}

// ProcessMetrics mapea un PID a sus métricas de uso de memoria.
var ProcessMetrics = make(map[uint]*Metrics)

// Estructuras para la Comunicación (Requests/Responses)
type InstructionResponse struct {
	Instruction string
	IsLast      bool
}

type MemoryRequest struct {
	PID  uint   `json:"pid"`
	Size int    `json:"size"`
	Path string `json:"path"`
}

type ReadRequest struct {
	Pid             uint `json:"pid"`
	PhysicalAddress int  `json:"physicalAddress"`
	Size            int  `json:"size"`
}

type WriteRequest struct {
	Pid             uint   `json:"pid"`
	PhysicalAddress int    `json:"physical_address"`
	Data            []byte `json:"data"`
}

type DumpMemoryRequest struct {
	Pid  uint
	Size int
}

type PIDRequest struct {
	PID uint `json:"pid"`
}

type FrameInfo struct {
	PID   uint `json:"pid"`
	Frame int  `json:"frame"`
}

type GroupedFrameInfo struct {
	PID    uint  `json:"pid"`
	Frames []int `json:"frames"`
}
