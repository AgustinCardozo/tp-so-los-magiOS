package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	ioHandler "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/services"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/config"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/log"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

const (
// TODO: revisar para que se pueda pasar cualquiera de los dos formatos
// NO borrar el comentario de ConfigPath
// ConfigPath = "io/configs/io.json" //"./configs/io.json"
// LogPath    = "io.log"
)

func main() {
	if len(os.Args) < 3 {
		slog.Error("no se indicó el nombre del dispositivo")
		return
	}

	models.IoName = strings.ToUpper(os.Args[1])
	ioPort := os.Args[2]

	ConfigPath := config.IOConfigPath()
	config.InitConfig(ConfigPath, &models.IoConfig)
	models.IoConfig.PortIo, _ = strconv.Atoi(ioPort)

	logPath, err := log.BuildLogPath("io_%s_%s", models.IoName, ioPort)
	if err != nil {
		slog.Error("No se pudo construir el log path", "err", err)
		return
	}

	log.InitLogger(logPath, models.IoConfig.LogLevel)

	slog.Info(fmt.Sprintf("Port IO: %d - IO: %s", models.IoConfig.PortIo, models.IoName))

	http.HandleFunc("GET /", handlers.HandshakeHandler(fmt.Sprintf("Bienvenido al módulo de IO - Dispositivo: %s", models.IoName)))
	http.HandleFunc("GET /io", handlers.HandshakeHandler("IO en funcionamiento 🚀"))
	http.HandleFunc("POST /io", ioHandler.SleepHandler())

	//  Iniciar el servidor HTTP del propio módulo en una gorutina
	go func() {
		err := server.InitServer(models.IoConfig.PortIo)
		if err != nil {
			slog.Error("error al inicializar el servidor de IO", "error", err)
			// Si el servidor no puede iniciar, el módulo no puede funcionar.
			// Usamos os.Exit para terminar la aplicación si esto falla.
			os.Exit(1)
		}
	}()

	// Esto le da una fracción de segundo al servidor del paso 1 para que esté
	// completamente listo y escuchando en el puerto.
	time.Sleep(100 * time.Millisecond)

	services.ConnectToKernel(models.IoName, models.IoConfig)

	// GESTION DE CIERRE
	var wg sync.WaitGroup
	wg.Add(1) // Le decimos que vamos a esperar a una goroutine.

	signal.Notify(models.Shutdown, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		defer wg.Done()
		sig := <-models.Shutdown
		slog.Debug("Señal recibida, iniciando cierre de módulo IO...", "signal", sig)

		// Llama a la nueva función bloqueante
		if err := services.NotifyDisconnection(); err != nil {
			slog.Error("El proceso de notificación de cierre falló.", "error", err)
		}
	}()
	wg.Wait()
	slog.Info("Módulo IO cerrado correctamente.")

	wg.Wait() // La ejecución principal se bloqueará aquí hasta que la goroutine llame a wg.Done().
	slog.Info("Módulo IO cerrado correctamente.")
}
