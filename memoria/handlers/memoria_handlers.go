package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/services"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func GetInstructionHandler(configPath string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		queryParams := r.URL.Query()
		pidStr := queryParams.Get("pid")
		pcStr := queryParams.Get("pc")

		pid, _ := strconv.ParseInt(pidStr, 10, 64)
		pc, _ := strconv.ParseInt(pcStr, 10, 64)

		instructionResult, isLast, err := services.GeInstruction(uint(pid), uint(pc))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			slog.Error(fmt.Sprintf("error: %s", err.Error()))
			return
		}

		instruction := models.InstructionResponse{
			Instruction: instructionResult,
			IsLast:      isLast,
		}
		slog.Info(fmt.Sprintf("## PID: <%d> - Obtener instrucción: <%d> - Instrucción: %s", pid, pc, instruction.Instruction))
		server.SendJsonResponse(w, instruction)
	}
}

// ReserveMemoryHandler implementa el flujo de admisión de 1 paso: valida espacio y crea si es posible.
func ReserveMemoryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var request models.MemoryRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, fmt.Sprintf("Error al parsear el cuerpo de la solicitud: %v", err), http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	err := services.ReserveMemory(request.PID, request.Size, request.Path)
	if err != nil {
		// El servicio devuelve error si no hay espacio o si falla algo más.
		slog.Warn("Fallo al reservar memoria para proceso", "pid", request.PID, "error", err)
		http.Error(w, err.Error(), http.StatusConflict) // 409 Conflict para "no hay espacio"
		return
	}

	slog.Info(fmt.Sprintf("## PID: <%d> - Proceso Creado - Tamaño: <%d>", request.PID, request.Size))
	w.WriteHeader(http.StatusOK)
}

func MemoryConfigHandler(w http.ResponseWriter, r *http.Request) {
	response := map[string]int{
		"page_size":        models.MemoryConfig.PageSize,
		"entries_per_page": models.MemoryConfig.EntriesPerPage,
		"number_of_levels": models.MemoryConfig.NumberOfLevels,
	}
	server.SendJsonResponse(w, response)
}

func ReadMemoryHandler(w http.ResponseWriter, r *http.Request) {
	var request models.ReadRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// El retardo de memoria se aplica dentro del servicio `Read`.
	value, err := services.Read(uint(request.Pid), request.PhysicalAddress, request.Size)
	if err != nil {
		// Manejo de errores centralizado
		var status int
		switch err {
		case services.ErrProcessNotFound:
			status = http.StatusNotFound
		case services.ErrMemoryViolation:
			status = http.StatusForbidden
		case services.ErrInvalidRead:
			status = http.StatusBadRequest
		default:
			status = http.StatusInternalServerError
		}
		slog.Warn("Error en operación de lectura", "pid", request.Pid, "addr", request.PhysicalAddress, "error", err)
		http.Error(w, err.Error(), status)
		return
	}

	slog.Info(fmt.Sprintf(
		"## PID: <%d> - <Lectura> - Dir. Física: <%d> - Tamaño: <%d> - LEIDO <%s>",
		request.Pid, request.PhysicalAddress, request.Size, value),
	)

	response := struct {
		Content []byte `json:"content"`
	}{Content: value}
	server.SendJsonResponse(w, response)
}

func SearchFrameHandler(w http.ResponseWriter, r *http.Request) {
	type Request struct {
		PID        uint `json:"pid"`
		PageNumber int  `json:"pageNumber"`
	}
	var request Request
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// El retardo por acceso a tablas de página se aplica dentro del servicio.
	frame := services.SearchFrame(request.PID, request.PageNumber)
	if frame == -1 {
		http.Error(w, "Frame no encontrado", http.StatusNotFound)
		return
	}

	type Response struct {
		Frame int `json:"frame"`
	}
	server.SendJsonResponse(w, Response{Frame: frame})
}

func DumpMemoryHandler() func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		var dumpRequest models.DumpMemoryRequest
		if err := json.NewDecoder(r.Body).Decode(&dumpRequest); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer r.Body.Close()

		if err := services.ExecuteDumpMemory(dumpRequest.Pid, dumpRequest.Size); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		server.SendJsonResponse(w, map[string]string{"result": "Ok"})
	}
}

func WriteHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var request models.WriteRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// El retardo de memoria se aplica dentro del servicio `WriteToMemory`.
	if err := services.WriteToMemory(request.Pid, request.PhysicalAddress, request.Data); err != nil {
		slog.Error("WRITE failed", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	slog.Info(fmt.Sprintf("## PID: <%d> - <Escritura> - Dir. Física: <%d> - Dato: <%s>", request.Pid, request.PhysicalAddress, string(bytes.Trim(request.Data, "\x00"))))
	w.WriteHeader(http.StatusOK)
}

func ReadPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	var request struct {
		PID        uint   `json:"pid"`
		PageNumber int    `json:"page_number"`
		Operacion  string `json:"operacion"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// El servicio se encargará de los retardos y la lógica de lectura.
	content, err := services.GetPageContent(request.PID, request.PageNumber)
	if err != nil {
		slog.Error("Error al leer página completa", "pid", request.PID, "page", request.PageNumber, "error", err)
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	frame, _ := services.GetFrameFromPage(request.PID, request.PageNumber)
	frameStart := frame * models.MemoryConfig.PageSize

	logMsg := fmt.Sprintf("## PID: <%d> - <Lectura Página por %s> - Dir. Física: <%d> - Tamaño: <%d> - VALOR:<%s>", request.PID, request.Operacion, frameStart, len(content), string(content))
	slog.Info(logMsg)

	server.SendJsonResponse(w, struct {
		Content []byte `json:"content"`
	}{Content: content})
}

func FramesInUseHandlerV2(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	slog.Debug("Memoria: Recibida solicitud para obtener Frames en Uso.")

	models.GlobalMemoryLock.RLock()
	defer models.GlobalMemoryLock.RUnlock()

	allFrames := make([]models.GroupedFrameInfo, 0)
	for pid, processFrames := range models.ProcessFramesTable {
		allFrames = append(allFrames, models.GroupedFrameInfo{
			PID:    pid,
			Frames: processFrames.Frames,
		})
	}

	response := map[string]interface{}{
		"status": "success",
		"data":   allFrames,
	}
	server.SendJsonResponse(w, response)
}

func MetricsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	pidStr := r.URL.Query().Get("pid")
	if pidStr == "" { // Si no se especifica PID, devolver todas las métricas
		models.GlobalMemoryLock.RLock()
		defer models.GlobalMemoryLock.RUnlock()
		server.SendJsonResponse(w, models.ProcessMetrics)
		return
	}

	pid, err := strconv.ParseUint(pidStr, 10, 32)
	if err != nil {
		http.Error(w, "PID inválido", http.StatusBadRequest)
		return
	}

	models.GlobalMemoryLock.RLock()
	defer models.GlobalMemoryLock.RUnlock()
	metrics, ok := models.ProcessMetrics[uint(pid)]
	if !ok {
		http.Error(w, "Proceso no encontrado", http.StatusNotFound)
		return
	}

	server.SendJsonResponse(w, metrics)
}
