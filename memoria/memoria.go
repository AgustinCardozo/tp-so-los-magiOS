package main


import(
	"fmt"
	"log/slog"
	"net/http"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/config"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/log"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/handlers"
)

func main() {
	config.InitConfig("memoria/configs/memoria.json", &models.ConfigMemoria)
	log.InitLogger("./logs/memoria.log", models.ConfigMemoria.LogLevel)
    slog.Info(fmt.Sprintf("Puerto MEMORIA: %d", models.ConfigMemoria.PortMemory))

	http.HandleFunc("/init", handlers.InitMemoryHandler) // Endpoint para inicialización del proceso desde Kernel
	http.HandleFunc("/request", handlers.HandleMemoryRequests)  // Endpoint para manejar las peticiones de las CPUs


	// Iniciar el servidor HTTP multihilo
	err := http.ListenAndServe(fmt.Sprintf(":%d", models.ConfigMemoria.PortMemory), nil)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al iniciar el servidor de Memoria: %v", err))
	}
}
