package models

import (
	"sync"
	"time"

	cpuModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/list"
)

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

type DeviceRequest struct {
	Pid            uint
	SuspensionTime int
}

type SyscallRequest struct {
	Pid    uint
	Type   string
	Values []string
}

var ConnectedDevicesMap = helpers.DeviceMap{M: make(map[string]models.Device)} //TODO: borrar despues
var ConnectedDeviceList list.ArrayList[models.Device]

var ConnectedCpuMap = helpers.CpuMap{M: make(map[string]*cpuModels.CpuN)}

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
	PID                uint                     // Identificador único del proceso
	ParentPID          int                      // Identificador del proceso padre
	PC                 int                      // Program Counter
	ME                 map[Estado]int           // Métricas de Estado: cuántas veces pasó por cada estado
	MT                 map[Estado]time.Duration // Métricas de Tiempo por Estado
	EstadoActual       Estado                   // Para saber en qué estado está actualmente
	UltimoCambio       time.Time                // Para medir el tiempo que pasa en cada estado
	PseudocodePath     string
	RafagaReal         float32  // Duración real de la rafaga actual
	Size               int      // Tamaño del proceso en memoria
	RafagaEstimada     float32  // Estimación de la próxima rafaga
	LastSyscallParams  []string // Para guardar los parámetros de la última syscall (ej: ["DISCO", "3000"])
	ExecutionStartTime time.Time
	BurstTimeConsumed  float32 //cuánto tiempo de CPU ya ha consumido un proceso en su ráfaga actual antes de ser desalojado.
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
	PID             uint
	PC              int
	StatusCodePCB   StatusCodePCB
	SyscallRequest  SyscallRequest
	ExecutionTimeMs float32
}

type StatusCodePCB int

const (
	NeedFinish         StatusCodePCB = 100
	NeedReplan         StatusCodePCB = 101
	NeedInterrupt      StatusCodePCB = 102
	NeedExecuteSyscall StatusCodePCB = 103
)

type Device struct {
	Name string `json:"name"`
	Ip   string `json:"ip"`
	Port int    `json:"port"`
}

type ProcessResponse struct {
	Pid          uint   `json:"pid"`
	EstadoActual Estado `json:"estadoActual"`
}

type ProcessRequest struct {
	Pid          uint   `json:"pid"`
	EstadoActual Estado `json:"estadoActual"`
}

var NotifyReady = make(chan int, 50)
var NotifyLongScheduler = make(chan int, 1)
var NotifyMediumScheduler = make(chan int, 1)
var Done = make(chan bool)
var SchedulerMutex sync.Mutex
var PlanningMutex sync.Mutex
var FinalizationWg sync.WaitGroup //se usa para que el longTermScheduler espere a que las goroutines de FinishProcess finalicen su comunicación con Memoria
var StopScheduler = make(chan bool)
