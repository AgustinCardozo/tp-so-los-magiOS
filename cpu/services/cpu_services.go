package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	kernelModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

func Fetch(request kernelModel.PCBExecuteRequest, cpuConfig *models.Config) memoriaModel.InstructionResponse {
	query := fmt.Sprintf("memoria/instruccion?pid=%d&pc=%d", request.PID, request.PC)
	slog.Info(fmt.Sprintf("## PID: %d - FETCH - Program Counter: %d", request.PID, request.PC))
	response, err := client.DoRequest(cpuConfig.PortMemory, cpuConfig.IpMemory, "GET", query, nil)

	var instructionResponse memoriaModel.InstructionResponse
	if err != nil || response.StatusCode != http.StatusOK {
		slog.Error(fmt.Sprintf("error en fetch de instrucción: %v", err))
		return instructionResponse
	}
	defer response.Body.Close()

	responseBody, _ := io.ReadAll(response.Body)
	err = json.Unmarshal(responseBody, &instructionResponse)
	if err != nil {
		slog.Error(fmt.Sprintf("error parseando JSON de instrucción: %v", err))
	}
	return instructionResponse
}

func DecodeAndExecute(pid uint, instruction string, cpuConfig *models.Config, isFinished *bool, isBlocked *bool, isSyscall *bool, syscallRequest *kernelModel.SyscallRequest) {
	parts := strings.Split(instruction, " ")
	command := parts[0]
	args := parts[1:]

	slog.Info(fmt.Sprintf("## PID: %d - Ejecutando: %s", pid, instruction))

	switch command {
	case "NOOP":
		increase_PC()
	case "WRITE":
		ExecuteWrite(pid, args)
	case "READ":
		ExecuteRead(pid, args)
	case "GOTO":
		ExecuteGoto(args)
	case "INIT_PROC", "EXIT":
		*syscallRequest = kernelModel.SyscallRequest{Pid: pid, Type: command, Values: args}
		*isSyscall = true
		*isFinished = true // EXIT finaliza, INIT_PROC el kernel decide
	case "IO", "DUMP_MEMORY":
		*syscallRequest = kernelModel.SyscallRequest{Pid: pid, Type: command, Values: args}
		*isSyscall = true
		*isBlocked = true
	default:
		slog.Error(fmt.Sprintf("Instrucción desconocida: %s", command))
		increase_PC()
	}
}

func ExecuteWrite(pid uint, args []string) {
	if len(args) < 2 {
		slog.Error("Argumentos insuficientes para WRITE")
		increase_PC()
		return
	}
	logicalAddress, err1 := strconv.Atoi(args[0])
	value := args[1]
	if err1 != nil {
		slog.Error("Dirección lógica inválida en WRITE")
		increase_PC()
		return
	}

	physicalAddress := TranslateAddress(pid, logicalAddress)
	if physicalAddress == -1 {
		slog.Warn("Violación de memoria en WRITE, no se puede continuar", "pid", pid, "addr", logicalAddress)
		increase_PC()
		return
	}

	pageNumber := logicalAddress / models.MemConfig.PageSize
	offset := logicalAddress % models.MemConfig.PageSize

	if IsEnabled() {
		content, found := Cache.Get(pid, pageNumber)
		if !found {
			content = getPageFromMemory(pid, pageNumber)
			if content == nil {
				increase_PC()
				return
			}
			frame := physicalAddress / models.MemConfig.PageSize
			Cache.Put(pid, pageNumber, frame, content)
		}

		Cache.Mutex.Lock()
		key := getEntryKey(pid, pageNumber)
		idx, _ := Cache.PageMap[key]
		entry := &Cache.Entries[idx]

		copy(entry.Content[offset:], []byte(value))
		entry.ModifiedBit = true
		entry.UseBit = true
		Cache.Mutex.Unlock()

		slog.Info(fmt.Sprintf("PID: %d Acción: ESCRIBIR - Dirección Física: %d - Valor: %s", pid, physicalAddress, value))
	} else {
		writeReq := models.WriteRequest{
			Pid:             pid,
			PhysicalAddress: physicalAddress,
			Data:            []byte(value),
		}
		body, _ := json.Marshal(writeReq)
		client.DoRequest(models.CpuConfig.PortMemory, models.CpuConfig.IpMemory, "POST", "memoria/write", body)
		slog.Info(fmt.Sprintf("PID: %d Acción: ESCRIBIR - Dirección Física: %d - Valor: %s", pid, physicalAddress, string(writeReq.Data)))
	}
	increase_PC()
}

func ExecuteRead(pid uint, args []string) {
	if len(args) < 2 {
		slog.Error("Argumentos insuficientes para READ")
		increase_PC()
		return
	}
	logicalAddress, err1 := strconv.Atoi(args[0])
	size, err2 := strconv.Atoi(args[1])
	if err1 != nil || err2 != nil {
		slog.Error("Argumentos inválidos para READ")
		increase_PC()
		return
	}

	physicalAddress := TranslateAddress(pid, logicalAddress)
	if physicalAddress == -1 {
		slog.Warn("Violación de memoria en READ, no se puede continuar", "pid", pid, "addr", logicalAddress)
		increase_PC()
		return
	}

	pageNumber := logicalAddress / models.MemConfig.PageSize
	offset := logicalAddress % models.MemConfig.PageSize

	var data []byte
	if IsEnabled() {
		content, found := Cache.Get(pid, pageNumber)
		if !found {
			content = getPageFromMemory(pid, pageNumber)
			if content == nil {
				increase_PC()
				return
			}
			frame := physicalAddress / models.MemConfig.PageSize
			Cache.Put(pid, pageNumber, frame, content)
		}
		data = content[offset : offset+size]
	} else {
		readReq := models.ReadRequest{Pid: pid, PhysicalAddress: physicalAddress, Size: size}
		jsonBody, _ := json.Marshal(readReq)
		response, err := client.DoRequest(models.CpuConfig.PortMemory, models.CpuConfig.IpMemory, "POST", "memoria/leerMemoria", jsonBody)
		if err == nil && response.StatusCode == http.StatusOK {
			defer response.Body.Close()
			var memResp struct {
				Content []byte `json:"content"`
			}
			json.NewDecoder(response.Body).Decode(&memResp)
			data = memResp.Content
		}
	}
	cleanData := bytes.Trim(data, "\x00")
	slog.Info(fmt.Sprintf("PID: %d Acción: LEER - Dirección Física: %d - Valor: %s", pid, physicalAddress, string(cleanData)))
	increase_PC()
}

func ExecuteGoto(args []string) {
	if len(args) < 1 {
		slog.Error("Falta argumento para GOTO")
		increase_PC()
		return
	}
	newPC, err := strconv.Atoi(args[0])
	if err != nil || newPC < 0 {
		slog.Error("Valor de GOTO inválido")
		increase_PC()
		return
	}
	models.CpuRegisters.PC = uint(newPC)
}

func getPageFromMemory(pid uint, pageNumber int) []byte {
	physicalAddress := TranslateAddress(pid, pageNumber*models.MemConfig.PageSize)
	if physicalAddress == -1 {
		slog.Error("No se pudo traducir la dirección para obtener la página de memoria", "pid", pid, "page", pageNumber)
		return nil
	}

	type PageRequest struct {
		PID        uint `json:"pid"`
		PageNumber int  `json:"page_number"`
	}
	req := PageRequest{PID: pid, PageNumber: pageNumber}
	body, err := json.Marshal(req)
	if err != nil {
		slog.Error("Error serializando PageRequest", "error", err)
		return nil
	}

	resp, err := client.DoRequest(models.CpuConfig.PortMemory, models.CpuConfig.IpMemory, "POST", "memoria/leerPagina", body)
	if err != nil || resp.StatusCode != http.StatusOK {
		slog.Error("Error solicitando página completa a memoria", "error", err)
		return nil
	}
	defer resp.Body.Close()

	var res struct {
		Content []byte `json:"content"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		slog.Error("Error decodificando página desde memoria", "error", err)
		return nil
	}
	slog.Info(fmt.Sprintf("PID: %d - Se leyó la página %d desde Memoria al Frame %d", pid, pageNumber, physicalAddress/models.MemConfig.PageSize))
	return res.Content
}

func increase_PC() {
	models.CpuRegisters.PC++
}
