package handlers

import(
	"encoding/json"
    "fmt"
	"net/http"
	"log/slog"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

func HandshakeWithKernel(cpuId string) error {
	slog.Info(fmt.Sprintf("Enviando handshake de CPU: %s a %s:%d", cpuId, models.ConfigCpu.IpKernel, models.ConfigCpu.PortKernel))
	data := map[string]interface{}{
		"id":   cpuId,
		"ip":   models.ConfigCpu.IpCpu,
		"port": models.ConfigCpu.PortCpu,
	}

	jsonData, _ := json.Marshal(data)

	_, err := client.DoRequest(models.ConfigCpu.PortKernel, models.ConfigCpu.IpKernel, "POST", "handshake-cpu", jsonData)
	return err
}

func HandleEjecutarProceso(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, "Recibido ejecutar proceso en CPU")
}

func HandleInterrupcion(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, "Interrupción recibida en CPU")
}