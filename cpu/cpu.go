package main

import(
	"fmt"
	"log/slog"
	"os"
	"net/http"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/config"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/log"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func main() {
	if len(os.Args) < 2 {
		slog.Error("Faltó el identificador de la CPU. Ejemplo: ./bin/cpu [identificador]")
		return
	}
	idCpu := os.Args[1]
	
	config.InitConfig("cpu/configs/cpu.json", &models.ConfigCpu)

	err := os.MkdirAll("./logs", os.ModePerm)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al crear el directorio de logs: %v", err))
		return
	}

	logFile := fmt.Sprintf("./logs/cpu_log_%s.log", idCpu)
	log.InitLogger(logFile, models.ConfigCpu.LogLevel)

    slog.Info(fmt.Sprintf("Puerto CPU: %d", models.ConfigCpu.PortCpu))
    
	//Handshake con kernel
	err = handlers.HandshakeWithKernel(idCpu)
    if err != nil {
        slog.Error("Fallo el handshake con Kernel", err)
        return
    }

    // CPU expone sus endpoints
    http.HandleFunc("/ejecutar-proceso", handlers.HandleEjecutarProceso)
    http.HandleFunc("/interrupcion", handlers.HandleInterrupcion)

    slog.Info(fmt.Sprintf("CPU %s esperando instrucciones en puerto %d", idCpu, models.ConfigCpu.PortCpu))
    server.InitServer(models.ConfigCpu.PortCpu)

}
