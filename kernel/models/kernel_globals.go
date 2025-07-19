package models

import (
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/list"
	cpuModels "github.comcom/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
)

// --- Estructuras movidas desde 'helpers' para romper el ciclo de dependencia ---

// CpuInfo es la representación interna de una CPU para el Kernel.
type CpuInfo struct {
	Port         int
	Ip           string
	Id           int
	IsFree       bool
	PIDExecuting uint
}

// CpuMap es un mapa seguro para la concurrencia que almacena las CPUs conectadas.
type CpuMap struct {
	mx sync.Mutex
	M  map[string]*CpuInfo
}

func (sMap *CpuMap) Set(key string, value *CpuInfo) {
	sMap.mx.Lock()
	sMap.M[key] = value
	sMap.mx.Unlock()
}

func (sMap *CpuMap) GetFirstFree() (*CpuInfo, bool) {
	sMap.mx.Lock()
	defer sMap.mx.Unlock()
	for _, cpu := range sMap.M {
		if cpu.IsFree {
			cpu.IsFree = false
			return cpu, true
		}
	}
	return nil, false
}

func (sMap *CpuMap) MarkAsFree(id string) {
	sMap.mx.Lock()
	defer sMap.mx.Unlock()
	if cpu, ok := sMap.M[id]; ok {
		cpu.IsFree = true
	}
}

func (cpuMap *CpuMap) GetCPUByPid(pid uint) *CpuInfo {
	cpuMap.mx.Lock()
	defer cpuMap.mx.Unlock()
	for _, cpu := range cpuMap.M {
		if cpu.PIDExecuting == pid {
			return cpu
		}
	}
	return nil
}

// --- Resto de las definiciones de los modelos ---

type Config struct {
	IpMemory           string  `json:"ip_memory"`
	PortMemory         int     `json:"port_memory"`
	IpKernel           string  `json:"ip_kernel"`
	PortKernel         int     `json:"port_kernel"`
	SchedulerAlgorithm string  `json:"scheduler_algorithm"`
	NewAlgorithm       string  `json:"new_algorithm"`
	Alpha              float32 `json:"alpha"`
	InitialEstimate    int     `json:"initial_estimate"`
	SuspensionTime     int     `json:"suspension_time"`
	LogLevel           string  `json:"log_level"`
}

var KernelConfig *Config
var ConnectedDeviceList list.ArrayList[models.Device]
var ConnectedCpuMap = CpuMap{M: make(map[string]*CpuInfo)}

type DeviceRequest struct {
	Pid            uint
	SuspensionTime int
}

type SyscallRequest struct {
	Pid    uint
	Type   string
	Values []string
}

type Estado string

const (
	EstadoNew               Estado = "NEW"
	EstadoReady             Estado = "READY"
	EstadoExecuting         Estado = "EXECUTING"
	EstadoBlocked           Estado = "BLOCKED"
	EstadoExit              Estado = "EXIT"
	EstadoSuspendidoReady   Estado = "SUSPREADY"
	EstadoSuspendidoBlocked Estado = "SUSPEND_BLOCKED"
)

type PCB struct {
	PID                uint
	ParentPID          int
	PC                 int
	ME                 map[Estado]int
	MT                 map[Estado]time.Duration
	EstadoActual       Estado
	UltimoCambio       time.Time
	PseudocodePath     string
	RafagaReal         float32
	Size               int
	RafagaEstimada     float32
	LastSyscallRequest SyscallRequest
	Mutex              sync.Mutex
}

type MemoryRequest struct {
	PID  uint   `json:"pid"`
	Size int    `json:"size"`
	Path string `json:"path"`
}

type EstadoPlanificador string

const (
	EstadoPlanificadorDetenido EstadoPlanificador = "STOP"
	EstadoPlanificadorActivo   EstadoPlanificador = "START"
)

type PCBExecuteRequest struct {
	PID            uint
	PC             int
	StatusCodePCB  StatusCodePCB
	SyscallRequest cpuModels.SyscallData
}

type StatusCodePCB int

const (
	NeedFinish         StatusCodePCB = 100
	NeedReplan         StatusCodePCB = 101
	NeedInterrupt      StatusCodePCB = 102
	NeedExecuteSyscall StatusCodePCB = 103
)

type ProcessResponse struct {
	Pid          uint   `json:"pid"`
	EstadoActual Estado `json:"estadoActual"`
}

type ProcessRequest struct {
	Pid          uint   `json:"pid"`
	EstadoActual Estado `json:"estadoActual"`
}

var NotifyReady = make(chan int, 1)
var NotifyLongScheduler = make(chan int, 1)
var NotifyMediumScheduler = make(chan int, 1)
var QueuesMutex sync.RWMutex
