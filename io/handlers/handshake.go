package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"io/ioutil"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

func SendHandshakeToKernel(name string) error {
	handshake := models.IoHandshake{
		Name: name,
		IP:   models.ConfigIo.IpIo,
		Port: models.ConfigIo.PortIo,
	}

	body, err := json.Marshal(handshake)
	if err != nil {
		return err
	}

	resp, err := client.DoRequest(models.ConfigIo.PortKernel, models.ConfigIo.IpKernel, "POST", "handshake", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("handshake fallido con status: %d", resp.StatusCode)
	}

	slog.Info("Handshake exitoso con Kernel")
	return nil
}

func HandleKernelMessages(w http.ResponseWriter, r *http.Request) {
	// Leer el cuerpo de la petición
	body, err := ioutil.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Error al leer el cuerpo de la solicitud", http.StatusBadRequest)
		return
	}

	// Procesar el mensaje del Kernel (esto depende de lo que envíe el Kernel)
	slog.Info(fmt.Sprintf("Mensaje recibido del Kernel: %s", string(body)))

	// Responder al Kernel (puedes personalizar la respuesta)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status": "OK", "message": "Mensaje recibido correctamente"}`))
}
