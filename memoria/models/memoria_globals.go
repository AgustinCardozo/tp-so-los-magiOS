package models

import (
	"sync"
)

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

type InstructionsResponse struct {
	Instruction map[uint][]string
}

type InstructionResponse struct {
	Instruction string
	IsLast      bool
}

type MemoryRequest struct {
	PID  uint   `json:"pid"`
	Size int    `json:"size"`
	Path string `json:"path"`
}

type InstructionRequest struct {
	Pid      uint
	PC       int
	PathName string
}

// Para READ
type ReadRequest struct {
	Pid             uint `json:"pid"`
	PhysicalAddress int  `json:"physicalAddress"`
	Size            int  `json:"size"`
}

type Metrics struct {
	PageTableAccesses  int
	InstructionFetches int
	SwapsOut           int //Salieron de memoria
	SwapsIn            int //Entraron a memoria
	Reads              int
	Writes             int
}

type Process struct {
	Pid     uint
	Size    int
	Pages   []PageEntry
	Metrics *Metrics // metricas del proceso
}

// Maps para procesos y métricas
var ProcessMetrics = make(map[uint]*Metrics)
var ProcessTable = make(map[uint]*Process)

type DumpMemoryRequest struct {
	Pid  uint
	Size int
}

type DumpMemoryResponse struct {
	Result string
}

var MemoryConfig *Config
var InstructionsMap map[uint][]string

type MemoryFrame struct {
	StartAddr int  // Dirección inicial en UserMemory
	IsFree    bool // Si el frame está disponible
}

var FrameTable []MemoryFrame

type ProcessFrames struct {
	PID    uint
	Frames []int
}

var ProcessFramesTable = make(map[uint]*ProcessFrames)

type SwapEntry struct {
	Offset int64 // posición inicial en archivo
	Size   int64 // tamaño en bytes del bloque de frames
}

var ProcessSwapTable = make(map[uint]SwapEntry)

type PIDRequest struct {
	PID uint `json:"pid"`
}

// Para buscar frames ocupados
type FrameUsage struct {
	Frame int  `json:"frame"`
	Pid   uint `json:"pid"`
}

type FramesInUseResponse struct {
	Frames []FrameUsage `json:"frames"`
}

// Espacio contiguo en memoria principal (usuario)
var UserMemory []byte

// Tabla jerarquica multinivel
type PageEntry struct {
	Frame    int  // Número de marco físico en UserMemory
	Presence bool // Presente en memoria física
	Use      bool // Bit de uso para reemplazo
	Modified bool // Bit de modificación
}

// PageTableLevel representa un nodo de la tabla de páginas multinivel.
// Puede ser un nodo interno con referecia a niveles inferiores o el nodo
// que contiene una entrada (Entry) con la información del marco físico.
type PageTableLevel struct {
	IsLeaf    bool                    // cuando es true es el nodo que contiene la entrada
	SubTables map[int]*PageTableLevel // Si no es el último nodo va a apuntar a un nodo inferior
	Entry     *PageEntry              // Si es el último nodo, contiene la entrada que apunta al marco físico
}

var PageTables = make(map[uint]*PageTableLevel)
var FreeFrames []bool // true si el frame está libre, false si está ocupado

// FrameInfo es una estructura para almacenar la información de un frame en uso.
type FrameInfo struct {
	PID   uint `json:"pid"`
	Frame int  `json:"frame"`
}

type GroupedFrameInfo struct { // Renombrada para evitar conflicto con models.FrameInfo original
	PID    uint  `json:"pid"`
	Frames []int `json:"frames"` // Un slice de frames
}

// ------------------- CONCURRENCIA: Mutex y Getters/Setters -------------------
var memoryMutex sync.RWMutex

// GetProcessTable obtiene una copia del mapa de procesos de forma segura
func GetProcessTable() map[uint]*Process {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	return ProcessTable
}

// GetProcess obtiene un proceso por PID de forma segura
func GetProcess(pid uint) (*Process, bool) {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	p, ok := ProcessTable[pid]
	return p, ok
}

// SetProcess actualiza o agrega un proceso de forma segura
func SetProcess(pid uint, proc *Process) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	ProcessTable[pid] = proc
}

// DeleteProcess elimina un proceso de forma segura
func DeleteProcess(pid uint) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	delete(ProcessTable, pid)
}

// GetProcessMetrics obtiene las métricas de un proceso de forma segura
func GetProcessMetrics(pid uint) (*Metrics, bool) {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	m, ok := ProcessMetrics[pid]
	return m, ok
}

// SetProcessMetrics actualiza las métricas de un proceso de forma segura
func SetProcessMetrics(pid uint, m *Metrics) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	ProcessMetrics[pid] = m
}

// DeleteProcessMetrics elimina las métricas de un proceso de forma segura
func DeleteProcessMetrics(pid uint) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	delete(ProcessMetrics, pid)
}

// GetPageTable obtiene la tabla de páginas de un proceso de forma segura
func GetPageTable(pid uint) (*PageTableLevel, bool) {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	t, ok := PageTables[pid]
	return t, ok
}

// SetPageTable actualiza la tabla de páginas de un proceso de forma segura
func SetPageTable(pid uint, t *PageTableLevel) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	PageTables[pid] = t
}

// DeletePageTable elimina la tabla de páginas de un proceso de forma segura
func DeletePageTable(pid uint) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	delete(PageTables, pid)
}

// GetInstructions obtiene las instrucciones de un proceso de forma segura
func GetInstructions(pid uint) ([]string, bool) {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	inst, ok := InstructionsMap[pid]
	return inst, ok
}

// SetInstructions actualiza las instrucciones de un proceso de forma segura
func SetInstructions(pid uint, inst []string) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	InstructionsMap[pid] = inst
}

// DeleteInstructions elimina las instrucciones de un proceso de forma segura
func DeleteInstructions(pid uint) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	delete(InstructionsMap, pid)
}

// GetProcessFrames obtiene los frames de un proceso de forma segura
func GetProcessFrames(pid uint) (*ProcessFrames, bool) {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	pf, ok := ProcessFramesTable[pid]
	return pf, ok
}

// SetProcessFrames actualiza los frames de un proceso de forma segura
func SetProcessFrames(pid uint, pf *ProcessFrames) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	ProcessFramesTable[pid] = pf
}

// DeleteProcessFrames elimina los frames de un proceso de forma segura
func DeleteProcessFrames(pid uint) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	delete(ProcessFramesTable, pid)
}

// GetProcessSwapEntry obtiene la entrada de swap de un proceso de forma segura
func GetProcessSwapEntry(pid uint) (SwapEntry, bool) {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	se, ok := ProcessSwapTable[pid]
	return se, ok
}

// SetProcessSwapEntry actualiza la entrada de swap de un proceso de forma segura
func SetProcessSwapEntry(pid uint, se SwapEntry) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	ProcessSwapTable[pid] = se
}

// DeleteProcessSwapEntry elimina la entrada de swap de un proceso de forma segura
func DeleteProcessSwapEntry(pid uint) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	delete(ProcessSwapTable, pid)
}

// GetFreeFrames obtiene una copia del slice de frames libres de forma segura
func GetFreeFrames() []bool {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	return append([]bool(nil), FreeFrames...)
}

// SetFreeFrame actualiza el estado de un frame de forma segura
func SetFreeFrame(idx int, free bool) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	FreeFrames[idx] = free
}

// GetFrameTable obtiene una copia del slice de frames de memoria de forma segura
func GetFrameTable() []MemoryFrame {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	return append([]MemoryFrame(nil), FrameTable...)
}

// SetFrameTable actualiza el slice de frames de memoria de forma segura
func SetFrameTable(frames []MemoryFrame) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	FrameTable = frames
}

// GetUserMemory obtiene una copia del slice de memoria de usuario de forma segura
func GetUserMemory() []byte {
	memoryMutex.RLock()
	defer memoryMutex.RUnlock()
	return append([]byte(nil), UserMemory...)
}

// SetUserMemory actualiza el slice de memoria de usuario de forma segura
func SetUserMemory(mem []byte) {
	memoryMutex.Lock()
	defer memoryMutex.Unlock()
	UserMemory = mem
}
