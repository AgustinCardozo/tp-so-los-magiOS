package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/services"
	kernelModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func ExecuteProcessHandler(cpuConfig *models.Config) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		var pcbRequest kernelModel.PCBExecuteRequest

		// Decodifica el request del Kernel (codificado en formato json).
		err := json.NewDecoder(r.Body).Decode(&pcbRequest)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Usamos el tipo correcto que espera el ciclo de instrucción
		request := pcbRequest

		models.CpuRegisters.PC = uint(request.PC)

		var isFinished, isBlocked, isSyscall bool = false, false, false
		var syscallRequest kernelModel.SyscallRequest

		models.InterruptControl.PID = int(request.PID)
		for !models.InterruptControl.InterruptPending && !isFinished && !isBlocked {
			// Pasamos la variable 'request' del tipo correcto
			fetchResult := services.Fetch(request, cpuConfig)

			if fetchResult.Instruction == "" {
				// Si no hay instrucción, probablemente el PC está fuera de rango, finalizamos.
				isFinished = true
				continue
			}

			services.DecodeAndExecute(request.PID, fetchResult.Instruction, cpuConfig, &isFinished, &isBlocked, &isSyscall, &syscallRequest)

			if !isFinished && fetchResult.IsLast {
				isFinished = fetchResult.IsLast
			}

			// Actualizamos el PC en nuestra variable local para el siguiente fetch
			request.PC = int(models.CpuRegisters.PC)
		}

		response := kernelModel.PCBExecuteRequest{
			PID: request.PID,
			PC:  request.PC,
		}

		if models.InterruptControl.InterruptPending {
			response.StatusCodePCB = kernelModel.NeedInterrupt
			slog.Debug("ExecuteProcessHandler need interrupt")
		}

		if isBlocked && !isSyscall {
			response.StatusCodePCB = kernelModel.NeedReplan
			slog.Debug("ExecuteProcessHandler need re-plan")
		}

		if isSyscall {
			response.SyscallRequest = syscallRequest
			if isBlocked || isFinished {
				// Si la syscall es bloqueante (IO) o finaliza (EXIT)
				response.StatusCodePCB = kernelModel.NeedExecuteSyscall
			}
		}

		if isFinished && !isBlocked && !models.InterruptControl.InterruptPending {
			response.StatusCodePCB = kernelModel.NeedFinish
			slog.Debug("ExecuteProcessHandler need finish")
		}

		// Limpieza final antes de responder
		models.InterruptControl.InterruptPending = false
		models.InterruptControl.PID = -1
		services.Cache.RemoveProcessFromCache(uint(request.PID))
		services.RemoveTLBEntriesByPID(uint(request.PID))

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
