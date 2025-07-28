package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/services"
	kernelModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func ExecuteProcessHandler(cpuConfig *models.Config) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		var instructionRequest memoriaModel.InstructionRequest

		// Decodifica el request (codificado en formato json).
		err := json.NewDecoder(r.Body).Decode(&instructionRequest)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		request := memoriaModel.InstructionRequest{
			Pid:      instructionRequest.Pid,
			PC:       instructionRequest.PC,
			PathName: instructionRequest.PathName,
		}

		models.CpuRegisters.PC = uint(request.PC)

		var isFinished, isBlocked, isSyscall bool = false, false, false
		var syscallRequest kernelModel.SyscallRequest

		// 1. INICIAMOS EL CRONÓMETRO del tiempo de ejecución usado en SJF y SRT
		startTime := time.Now()

		models.InterruptControl.PID = int(instructionRequest.Pid)
		for !models.InterruptControl.InterruptPending && !isFinished && !isBlocked {
			fetchResult := services.Fetch(request, cpuConfig)

			if fetchResult.Instruction == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}

			services.DecodeAndExecute(instructionRequest.Pid, fetchResult.Instruction, cpuConfig, &isFinished, &isBlocked, &isSyscall, &syscallRequest)

			if !isFinished && fetchResult.IsLast {
				isFinished = fetchResult.IsLast
			}

			request.PC = int(models.CpuRegisters.PC)
		}

		// 2. CALCULAMOS EL TIEMPO TOTAL DE EJECUCIÓN
		executionTime := time.Since(startTime)

		// Preparamos la respuesta para el Kernel
		response := kernelModel.PCBExecuteRequest{
			PID:             request.Pid,
			PC:              request.PC,
			ExecutionTimeMs: float32(executionTime.Milliseconds()), // 3. ASIGNAMOS SIEMPRE EL TIEMPO
		}

		// Asignamos el StatusCode correspondiente según el motivo de la finalización
		if models.InterruptControl.InterruptPending {
			response.StatusCodePCB = kernelModel.NeedInterrupt
			slog.Debug("ExecuteProcessHandler: Interrupción recibida, devolviendo NeedInterrupt.")
		} else if isSyscall {
			response.StatusCodePCB = kernelModel.NeedExecuteSyscall
			response.SyscallRequest = syscallRequest
			slog.Debug("ExecuteProcessHandler: Syscall solicitada, devolviendo NeedExecuteSyscall.")
		} else if isFinished {
			response.StatusCodePCB = kernelModel.NeedFinish
			slog.Debug("ExecuteProcessHandler: Proceso finalizado, devolviendo NeedFinish.")
		} else if isBlocked {
			response.StatusCodePCB = kernelModel.NeedReplan
			slog.Debug("ExecuteProcessHandler: Proceso bloqueado, devolviendo NeedReplan.")
		}

		// Reiniciamos la bandera de interrupción y enviamos la respuesta
		models.InterruptControl.InterruptPending = false
		server.SendJsonResponse(w, response)
	}
}

func InterruptProcessHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		var pid int
		if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
			http.Error(w, "PID inválido", http.StatusBadRequest)
			return
		}

		slog.Debug("Interrupción recibida", slog.Int("pid", pid))

		if pid == models.InterruptControl.PID {
			slog.Debug("Interrupción informada al cpu", slog.Int("pid", pid))
			models.InterruptControl.InterruptPending = true
			w.WriteHeader(http.StatusOK)
		} else {
			slog.Error("No existe ese proceso ejecutandose en esta cpu para interrumpirlo", slog.Int("pid", pid))
			w.WriteHeader(http.StatusBadRequest)
		}

	}
}
