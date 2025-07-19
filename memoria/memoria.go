package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"

	memoryHandler "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/log"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func main() {
	if len(os.Args) < 2 {
		slog.Error("Se debe indicar el archivo de configuración como argumento.")
		return
	}

	configPath := os.Args[1]
	logPath, err := log.BuildLogPath("memoria")
	if err != nil {
		slog.Error(fmt.Sprintf("No se pudo preparar el archivo de log: %v", err))
		return
	}

	// Inicializa configuración, logger, UserMemory, FreeFrames, etc.
	helpers.InitMemory(configPath, logPath)

	// --- Registro de Endpoints ---
	http.HandleFunc("GET /", handlers.HandshakeHandler("Bienvenido al módulo de Memoria"))
	http.HandleFunc("GET /config/memoria", memoryHandler.MemoryConfigHandler)

	// Peticiones de CPU
	http.HandleFunc("GET /memoria/instruccion", memoryHandler.GetInstructionHandler(models.MemoryConfig.ScriptsPath))
	http.HandleFunc("POST /memoria/buscarFrame", memoryHandler.SearchFrameHandler)
	http.HandleFunc("POST /memoria/leerPagina", memoryHandler.ReadPageHandler)
	http.HandleFunc("POST /memoria/leerMemoria", memoryHandler.ReadMemoryHandler)
	http.HandleFunc("POST /memoria/write", memoryHandler.WriteHandler)

	// Peticiones del Kernel
	http.HandleFunc("POST /memoria/cargarpcb", memoryHandler.ReserveMemoryHandler)
	http.HandleFunc("POST /memoria/liberarpcb", memoryHandler.EndProcessHandler)
	http.HandleFunc("POST /memoria/swapOut", memoryHandler.PutProcessInSwapHandler)
	http.HandleFunc("POST /memoria/swapIn", memoryHandler.RemoveProcessInSwapHandler)

	// Rutas de Debugging y Monitoreo
	http.HandleFunc("POST /memoria/dump-memory", memoryHandler.DumpMemoryHandler())
	http.HandleFunc("GET /memoria/v2/framesOcupados", memoryHandler.FramesInUseHandlerV2)
	http.HandleFunc("GET /memoria/metrics", memoryHandler.MetricsHandler)

	slog.Debug("Memoria lista para recibir peticiones.")

	err = server.InitServer(models.MemoryConfig.PortMemory)
	if err != nil {
		slog.Error(fmt.Sprintf("error initializing server: %v", err))
		panic(err)
	}
}
