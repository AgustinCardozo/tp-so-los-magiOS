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
		err := json.NewDecoder(r.Body).Decode(&pcbRequest)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Inicializar registros y control de interrupción para este proceso.
		request := pcbRequest
		models.CpuRegisters.PC = uint(request.PC)
		models.InterruptControl.PID = int(request.PID)
		models.InterruptControl.InterruptPending = false // Asegurarse de empezar sin interrupciones pendientes.

		var isFinished, isBlocked, isSyscall bool
		var syscallRequest kernelModel.SyscallRequest

		// Bucle del Ciclo de Instrucción
		for !models.InterruptControl.InterruptPending && !isFinished && !isBlocked {
			fetchResult := services.Fetch(request, cpuConfig)

			if fetchResult.Instruction == "" {
				// Si no hay instrucción (PC inválido), se considera finalizado.
				isFinished = true
				continue
			}

			services.DecodeAndExecute(request.PID, fetchResult.Instruction, cpuConfig, &isFinished, &isBlocked, &isSyscall, &syscallRequest)

			if !isFinished && fetchResult.IsLast {
				isFinished = true
			}

			// Actualizar el PC para el siguiente ciclo.
			request.PC = int(models.CpuRegisters.PC)
		}

		// Preparar la respuesta para el Kernel
		response := kernelModel.PCBExecuteRequest{
			PID: request.PID,
			PC:  request.PC,
		}

		// Determinar el motivo de la devolución del PCB
		if isFinished {
			response.StatusCodePCB = kernelModel.NeedFinish
			slog.Debug("ExecuteProcessHandler: Proceso finalizado (EXIT o fin de instrucciones)")
		} else if models.InterruptControl.InterruptPending {
			response.StatusCodePCB = kernelModel.NeedInterrupt
			slog.Debug("ExecuteProcessHandler: Desalojado por interrupción")
		} else if isBlocked { // Esto ocurre por syscalls bloqueantes como IO o DUMP
			response.StatusCodePCB = kernelModel.NeedExecuteSyscall
			response.SyscallRequest = syscallRequest
			slog.Debug("ExecuteProcessHandler: Bloqueado por syscall")
		} else {
			// Si no es ninguna de las anteriores, es un caso inesperado. Replanificar por seguridad.
			response.StatusCodePCB = kernelModel.NeedReplan
			slog.Warn("ExecuteProcessHandler: Motivo de desalojo no determinado, se solicita replanificación")
		}

		// --- LIMPIEZA DE CONTEXTO ---
		// Esta sección se ejecuta SIEMPRE que un proceso deja la CPU.
		slog.Debug("Limpiando contexto de la CPU para el proceso", "pid", request.PID)
		services.RemoveTLBEntriesByPID(uint(request.PID))
		services.Cache.RemoveProcessFromCache(uint(request.PID))
		models.InterruptControl.PID = -1 // Marcar que no hay ningún proceso ejecutando.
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

		// Solo marcamos la interrupción si el PID coincide con el que se está ejecutando.
		if pid == uint(models.InterruptControl.PID) {
			slog.Debug("Interrupción marcada para el proceso en ejecución", "pid", pid)
			models.InterruptControl.InterruptPending = true
			w.WriteHeader(http.StatusOK)
		} else {
			slog.Warn("Se intentó interrumpir un PID que no está en ejecución en esta CPU", "pid_solicitado", pid, "pid_ejecutando", models.InterruptControl.PID)
			w.WriteHeader(http.StatusConflict) // 409 Conflict es más apropiado que 400 Bad Request.
		}
	}
}
