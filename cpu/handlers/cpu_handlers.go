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
		if err := json.NewDecoder(r.Body).Decode(&pcbRequest); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		request := pcbRequest
		models.CpuRegisters.PC = uint(request.PC)
		models.InterruptControl.PID = int(request.PID)
		models.InterruptControl.InterruptPending = false

		var isFinished, isBlocked, isSyscall bool
		var syscallData models.SyscallData

		for !models.InterruptControl.InterruptPending && !isFinished && !isBlocked {
			fetchResult := services.Fetch(request, cpuConfig)
			if fetchResult.Instruction == "" {
				isFinished = true
				continue
			}

			services.DecodeAndExecute(request.PID, fetchResult.Instruction, cpuConfig, &isFinished, &isBlocked, &isSyscall, &syscallData)

			if !isFinished && fetchResult.IsLast {
				isFinished = true
			}
			request.PC = int(models.CpuRegisters.PC)
		}

		// Usamos un struct anónimo para la respuesta para incluir nuestro SyscallData
		response := struct {
			PID            uint
			PC             int
			StatusCodePCB  kernelModel.StatusCodePCB
			SyscallRequest models.SyscallData
		}{
			PID: request.PID,
			PC:  request.PC,
		}

		if models.InterruptControl.InterruptPending {
			response.StatusCodePCB = kernelModel.NeedInterrupt
		} else if isFinished {
			response.StatusCodePCB = kernelModel.NeedFinish
			response.SyscallRequest = syscallData
		} else if isBlocked {
			response.StatusCodePCB = kernelModel.NeedExecuteSyscall
			response.SyscallRequest = syscallData
		} else if isSyscall {
			response.StatusCodePCB = kernelModel.NeedExecuteSyscall
			response.SyscallRequest = syscallData
		}

		services.RemoveTLBEntriesByPID(uint(request.PID))
		services.Cache.RemoveProcessFromCache(uint(request.PID))
		models.InterruptControl.PID = -1
		models.InterruptControl.InterruptPending = false

		server.SendJsonResponse(w, response)
	}
}

func InterruptProcessHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		var pid uint
		if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
			http.Error(w, "PID inválido", http.StatusBadRequest)
			return
		}
		slog.Debug("Solicitud de interrupción recibida", "pid", pid)
		if pid == uint(models.InterruptControl.PID) {
			slog.Debug("Interrupción marcada para el proceso en ejecución", "pid", pid)
			models.InterruptControl.InterruptPending = true
			w.WriteHeader(http.StatusOK)
		} else {
			slog.Warn("Se intentó interrumpir un PID que no está en ejecución en esta CPU", "pid_solicitado", pid, "pid_ejecutando", models.InterruptControl.PID)
			w.WriteHeader(http.StatusConflict)
		}
	}
}
