package main

<<<<<<< Updated upstream
func main() {

}
=======
import (
	"fmt"
	ioHandler "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/services"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/config"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/log"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
	"log/slog"
	"net/http"
	"os"
	"strconv"
)
type Config struct {
	IPIO     string `json:"ip_io"`
	PortIO   int    `json:"port_io"`
	LogLevel string `json:"log_level"`
}

const (
	ConfigPath = "io/configs/io.json"
//	LogPath    = "io.log"
)

func main() {
	
	if len(os.Args) < 3 {
		slog.Error("no se indicó el nombre del dispositivo")
		return
	}

	ioName := os.Args[1]
	ioPort := os.Args[2]

	config.InitConfig(ConfigPath, &models.IoConfig)
	models.IoConfig.PortIo, _ = strconv.Atoi(ioPort)

	logPath, err := log.BuildLogPath("io_%s", ioName)
	if err != nil {
		slog.Error("No se pudo construir el log path", "err", err)
		return
	}

	log.InitLogger(logPath, models.IoConfig.LogLevel)

	slog.Debug(fmt.Sprintf("Port IO: %d", models.IoConfig.PortIo))

	services.ConnectToKernel(ioName, models.IoConfig)

	http.HandleFunc("GET /", handlers.HandshakeHandler(fmt.Sprintf("Bienvenido al módulo de IO - Dispositivo: %s", ioName)))
	http.HandleFunc("GET /io", handlers.HandshakeHandler("IO en funcionamiento 🚀"))
	http.HandleFunc("POST /io", ioHandler.SleepHandler())

	err = server.InitServer(models.IoConfig.PortIo)
	if err != nil {
		slog.Error(fmt.Sprintf("error initializing server: %v", err))
		panic(err)
	}
		// Cargar configuración
		config := cargarConfig("configs/config_io.json")

		// Crear Logger
		logFile, _ := os.OpenFile("io.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		defer logFile.Close()
		logger := log.New(logFile, "", log.LstdFlags)
	
		// Crear Servicio y Handler
		service := services.NewIOService(logger)
		handler := handlers.NewIOHandler(service)
	
		// Configurar servidor HTTP
		http.HandleFunc("/io", handler.ManejarIO)
	
		addr := fmt.Sprintf("%s:%d", config.IPIO, config.PortIO)
		fmt.Printf("🚀 IO levantado en %s\n", addr)
		log.Fatal(http.ListenAndServe(addr, nil))
	}
	
	func cargarConfig(path string) Config {
		file, err := os.Open(path)
		if err != nil {
			log.Fatalf("No se pudo abrir el archivo de configuración: %v", err)
		}
		defer file.Close()
	
		var cfg Config
		if err := json.NewDecoder(file).Decode(&cfg); err != nil {
			log.Fatalf("Error parseando archivo de configuración: %v", err)
		}
		return cfg
	}
>>>>>>> Stashed changes
