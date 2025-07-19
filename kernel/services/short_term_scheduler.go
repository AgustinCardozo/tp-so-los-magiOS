package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

func StartShortTermScheduler() {
	for {
		<-models.NotifyReady
		slog.Debug("Planificador de Corto Plazo notificado")
		SelectToExecute()
	}
}

func SelectToExecute() {
	for {
		cpu, ok := models.ConnectedCpuMap.GetFirstFree()
		if !ok {
			return
		}

		models.QueuesMutex.Lock()
		if models.QueueReady.Size() == 0 {
			models.ConnectedCpuMap.MarkAsFree(strconv.Itoa(cpu.Id))
			models.QueuesMutex.Unlock()
			return
		}
		pcb, _ := models.QueueReady.Dequeue()
		MoveProcessToStateProtected(pcb.PID, models.EstadoExecuting)
		models.QueuesMutex.Unlock()

		cpu.PIDExecuting = pcb.PID
		models.ConnectedCpuMap.Set(strconv.Itoa(cpu.Id), cpu)
		go runProcessInCPU(pcb, *cpu)
	}
}

func runProcessInCPU(pcb *models.PCB, cpu helpers.CpuInfo) {
	CPUID := strconv.Itoa(cpu.Id)
	defer func() {
		models.ConnectedCpuMap.MarkAsFree(CPUID)
		slog.Debug("CPU liberada", "cpu_id", CPUID)
		NotifyToReady()
	}()

	inicioEjecucion := time.Now()
	result := ExecuteProcess(pcb, cpu)
	tiempoEjecutado := time.Since(inicioEjecucion)

	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()

	currentPCB, _, found := FindPCBInAnyQueueProtected(pcb.PID)
	if !found || currentPCB.EstadoActual != models.EstadoExecuting {
		slog.Warn("Proceso ya no se encontraba en EXEC al finalizar ráfaga.", "pid", pcb.PID)
		return
	}

	currentPCB.PC = result.PC
	if models.KernelConfig.SchedulerAlgorithm != "FIFO" {
		currentPCB.RafagaReal += float32(tiempoEjecutado.Milliseconds())
		currentPCB.RafagaEstimada = models.KernelConfig.Alpha*currentPCB.RafagaReal + (1-models.KernelConfig.Alpha)*currentPCB.RafagaEstimada
	}

	switch result.StatusCodePCB {
	case models.NeedFinish:
		MoveProcessToStateProtected(currentPCB.PID, models.EstadoExit)
		StartLongTermScheduler()
	case models.NeedReplan, models.NeedInterrupt:
		slog.Info(fmt.Sprintf("## (%d) - Desalojado, pasando a READY", currentPCB.PID))
		MoveProcessToStateProtected(currentPCB.PID, models.EstadoReady)
	case models.NeedExecuteSyscall:
		kernelSyscall := models.SyscallRequest{
			Pid:    currentPCB.PID,
			Type:   result.SyscallRequest.Type,
			Values: result.SyscallRequest.Values,
		}

		isBlocking := kernelSyscall.Type == "IO" || kernelSyscall.Type == "DUMP_MEMORY"
		if isBlocking {
			if kernelSyscall.Type == "IO" {
				ExecuteIO(kernelSyscall)
			} else {
				ExecuteDUMP(kernelSyscall)
			}
		} else {
			ExecuteSyscall(kernelSyscall, nil)
			slog.Debug("Syscall no bloqueante ejecutada, moviendo proceso a READY", "pid", currentPCB.PID)
			MoveProcessToStateProtected(currentPCB.PID, models.EstadoReady)
		}
	}
}

func ExecuteProcess(pcb *models.PCB, cpu helpers.CpuInfo) models.PCBExecuteRequest {
	var pcbRequest = struct {
		PID uint
		PC  int
	}{PID: pcb.PID, PC: pcb.PC}
	bodyRequest, err := json.Marshal(pcbRequest)
	if err != nil {
		slog.Error("Error al serializar PCB para CPU", "error", err)
		return models.PCBExecuteRequest{PID: pcb.PID, PC: pcb.PC, StatusCodePCB: models.NeedReplan}
	}
	url := fmt.Sprintf("http://%s:%d/cpu/exec", cpu.Ip, cpu.Port)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(bodyRequest))
	if err != nil {
		slog.Error("Error enviando el PCB a CPU, devolviendo a READY", "cpu_id", cpu.Id, "err", err)
		AddProcessToReady(pcb)
		return models.PCBExecuteRequest{PID: pcb.PID, StatusCodePCB: models.NeedReplan}
	}
	defer resp.Body.Close()

	var pcbResponse models.PCBExecuteRequest
	if err := json.NewDecoder(resp.Body).Decode(&pcbResponse); err != nil {
		slog.Error("Error al decodificar respuesta de CPU, devolviendo a READY", "error", err)
		AddProcessToReady(pcb)
	}
	return pcbResponse
}

func AddProcessToReady(pcb *models.PCB) {
	models.QueuesMutex.Lock()
	defer models.QueuesMutex.Unlock()
	MoveProcessToStateProtected(pcb.PID, models.EstadoReady)
}

func AddProcessToReadyProtected(pcb *models.PCB) {
	switch models.KernelConfig.SchedulerAlgorithm {
	case "FIFO":
		models.QueueReady.Add(pcb)
	case "SJF", "SRT":
		procesoInsertado := false
		for i := 0; i < models.QueueReady.Size(); i++ {
			procesoIterado, _ := models.QueueReady.Get(i)
			if pcb.RafagaEstimada < procesoIterado.RafagaEstimada {
				models.QueueReady.Insert(i, pcb)
				procesoInsertado = true
				break
			}
		}
		if !procesoInsertado {
			models.QueueReady.Add(pcb)
		}
		if models.KernelConfig.SchedulerAlgorithm == "SRT" {
			processToInterrupt := GetPCBConMayorRafagaRestante()
			if processToInterrupt != nil && processToInterrupt.PID != pcb.PID {
				rafagaRestante := processToInterrupt.RafagaEstimada - processToInterrupt.RafagaReal
				if pcb.RafagaEstimada < rafagaRestante {
					cpu := models.ConnectedCpuMap.GetCPUByPid(processToInterrupt.PID)
					if cpu != nil {
						go SendInterruption(processToInterrupt.PID, cpu.Port, cpu.Ip)
					}
				}
			}
		}
	}
}

func NotifyToReady() {
	select {
	case models.NotifyReady <- 1:
	default:
	}
}
