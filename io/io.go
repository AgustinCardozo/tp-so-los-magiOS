package main

import(
	"fmt"
	"log/slog"
	"os"
	"net/http"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/config"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/log"
)

func main() {
    if len(os.Args)<2{
		slog.Error("Faltó el nombre de la interfaz de IO")
		return
	}
	name := os.Args[1]

	config.InitConfig("io/configs/io.json", &models.ConfigIo)

	log.InitLogger("./logs/io.log", models.ConfigIo.LogLevel)

    slog.Info(fmt.Sprintf("Puerto IO: %d Interfaz: %s", models.ConfigIo.PortIo, name))

	err := handlers.SendHandshakeToKernel(name)
	if err != nil {
		slog.Error("Error durante handshake con kernel", err)
		return
	}

	http.HandleFunc("/message", handlers.HandleKernelMessages)

	slog.Info(fmt.Sprintf("Esperando mensajes del Kernel en puerto %d...", models.ConfigIo.PortIo))
	err = http.ListenAndServe(fmt.Sprintf(":%d", models.ConfigIo.PortIo), nil)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al iniciar el servidor: %v", err))
	}

}
