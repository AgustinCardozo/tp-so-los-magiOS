package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/handlers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/config"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/log"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/server"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if len(os.Args) < 3 {
		slog.Error("Faltan los parámetros necesarios: archivo_pseudocodigo y tamaño_proceso")
		fmt.Println("Uso: ./bin/kernel [archivo_pseudocodigo] [tamanio_proceso] [...args]")
		return
	}

	// Argumentos
	pseudocodeFile := os.Args[1]
	processSize := os.Args[2]   
	additionalArgs := os.Args[3:]
    
	//convertir processSize de string a entero
	processSizeInt, err := strconv.Atoi(processSize)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al convertir el tamaño del proceso: %v", err))
		return
	}

	config.InitConfig("kernel/configs/kernel.json", &models.ConfigKernel)
	log.InitLogger("./logs/kernel.log", models.ConfigKernel.LogLevel)

	logger.Info(fmt.Sprintf("Puerto KERNEL: %d IP: %s", models.ConfigKernel.PortKernel, models.ConfigKernel.IpKernel))

    //Iniciar el proceso en Memoria
	err = services.InitializeMemoryProcess(pseudocodeFile, processSizeInt, additionalArgs)
	if err != nil {
	    slog.Error(fmt.Sprintf("Error al inicializar el proceso en Memoria: %v", err))
		return
	}    

	//Iniciar comunicacion con IO
	http.HandleFunc("/handshake", handlers.HandleIoHandshake)

	//conexiones CPU
	http.HandleFunc("/handshake-cpu", handlers.HandleCpuHandshake)
    http.HandleFunc("/send-process", handlers.HandleSendProcess) // Por implementar
    http.HandleFunc("/send-interrupt", handlers.HandleSendInterrupt) // Por implementar


    //Iniciar servidor
	err = server.InitServer(models.ConfigKernel.PortKernel)
	if err != nil {
		slog.Error("Error al iniciar el servidor Kernel", err)
	}
}