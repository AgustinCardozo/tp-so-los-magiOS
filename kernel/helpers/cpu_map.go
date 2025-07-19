package helpers

import (
	"sync"
)

// CpuInfo es la representación interna de una CPU para el Kernel.
// Al ser local a este paquete, se rompe el ciclo de dependencia.
type CpuInfo struct {
	Port         int
	Ip           string
	Id           int
	IsFree       bool
	PIDExecuting uint
}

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
