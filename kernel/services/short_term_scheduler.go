package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	cpuModels "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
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

func runProcessInCPU(pcb *models.PCB, cpu cpuModels.CpuN) {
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

	currentPCB, _, found := FindPCBInAnyQueueProtected(pcb.PID)
	if !found || currentPCB.EstadoActual != models.EstadoExecuting {
		slog.Warn("Proceso ya no se encontraba en EXEC al finalizar ráfaga", "pid", pcb.PID)
		models.QueuesMutex.Unlock()
		return
	}

	currentPCB.PC = result.PC
	if models.KernelConfig.SchedulerAlgorithm == "SJF" || models.KernelConfig.SchedulerAlgorithm == "SRT" {
		currentPCB.RafagaReal += float32(tiempoEjecutado.Milliseconds())
		currentPCB.RafagaEstimada = models.KernelConfig.Alpha*currentPCB.RafagaReal + (1-models.KernelConfig.Alpha)*currentPCB.RafagaEstimada
	}

	// Quitamos el proceso de la cola de EXEC antes de manejar su próximo estado
	// El estado actual en el PCB ya fue actualizado por la syscall/transición
	MoveProcessToStateProtected(currentPCB.PID, currentPCB.EstadoActual)
	models.QueuesMutex.Unlock()

	switch result.StatusCodePCB {
	case models.NeedFinish:
		EndProcess(currentPCB.PID, "Finalización normal por EXIT")
	case models.NeedReplan, models.NeedInterrupt:
		slog.Info(fmt.Sprintf("## (%d) - Desalojado, pasando a READY", currentPCB.PID))
		AddProcessToReady(currentPCB)
	case models.NeedExecuteSyscall:
		if result.SyscallRequest.Type == "IO" {
			ExecuteIO(result)
		} else if result.SyscallRequest.Type == "DUMP_MEMORY" {
			ExecuteDUMP(result)
		} else {
			ExecuteSyscall(result.SyscallRequest, nil)
		}
	}
}

func ExecuteProcess(pcb *models.PCB, cpu cpuModels.CpuN) models.PCBExecuteRequest {
	var pcbExecute models.PCBExecuteRequest
	pcbExecute.PID = pcb.PID
	pcbExecute.PC = pcb.PC

	bodyRequest, err := json.Marshal(pcbExecute)
	if err != nil {
		slog.Error("Error al serializar PCB para CPU", "error", err)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}

	url := fmt.Sprintf("http://%s:%d/cpu/exec", cpu.Ip, cpu.Port)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(bodyRequest))
	if err != nil {
		slog.Error("Error enviando el PCB a CPU", "cpu_id", cpu.Id, "err", err)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Error("Respuesta inesperada de CPU", "status", resp.StatusCode)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}

	err = json.NewDecoder(resp.Body).Decode(&pcbExecute)
	if err != nil {
		slog.Error("Error al decodificar respuesta de CPU", "error", err)
		return models.PCBExecuteRequest{StatusCodePCB: models.NeedReplan}
	}
	return pcbExecute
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
