package services

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

// este servicio realiza la conexión con kernel.
func ConnectToKernel(ioName string, ioConfig *models.Config) {
	//Crea y codifica la request de conexion a Kernel
	var request = models.Device{Name: ioName, Ip: ioConfig.IpIo, Port: ioConfig.PortIo}
	body, err := json.Marshal(request)

	if err != nil {
		slog.Error(fmt.Sprintf("error: %v", err))
		panic(err)
	}

	//Envia la request de conexion a Kernel
	_, err = client.DoRequest(ioConfig.PortKernel, ioConfig.IpKernel, "POST", "kernel/dispositivos", body)

	if err != nil {
		slog.Error(fmt.Sprintf("error: %v", err))
		panic(err)
	}

	slog.Debug("Dispositivo registrado exitosamente con el Kernel", "nombre", ioName)
	slog.Debug(fmt.Sprintf("%%# IO: %s - Registrado en Kernel - IO: %s:%d - Kernel: %s:%d",
		ioName,
		ioConfig.IpIo, ioConfig.PortIo,
		ioConfig.IpKernel, ioConfig.PortKernel))
}

func notifyKernel(pid uint, message string, ioConfig *models.Config) {
	//Crea y codifica la request de conexion a Kernel
	var request = models.DeviceResponse{Pid: pid, Reason: message, Port: ioConfig.PortIo, Name: models.IoName}
	body, err := json.Marshal(request)

	if err != nil {
		slog.Error(fmt.Sprintf("error: %v", err))
		panic(err)
	}

	slog.Debug("Se envía notificación de finalización de dispositivo.")
	//Envia la request de conexion a Kernel
	_, err = client.DoRequest(ioConfig.PortKernel, ioConfig.IpKernel, "POST", "kernel/informar-io-finalizada", body)

	if err != nil {
		slog.Error(fmt.Sprintf("error: %v", err))
		panic(err)
	}
}

func Sleep(pid uint, suspensionTime int) {
	slog.Info(fmt.Sprintf("## PID: %d - Inicio de IO - Tiempo: %d", pid, suspensionTime))
	slog.Debug(fmt.Sprintf("[%d] zzzzzzzzzz", pid))
	time.Sleep(time.Duration(suspensionTime) * time.Millisecond)
	slog.Debug("quién me desperto?? (mirada que juzga)")
	slog.Info(fmt.Sprintf("## PID: %d - Fin de IO", pid))
	notifyKernel(pid, "Fin de IO", models.IoConfig)
}

func NotifyDisconnection() {
	// Creamos la solicitud como antes
	const InvalidPid uint = 10000000
	var request = models.DeviceResponse{Pid: InvalidPid, Reason: "KILL", Port: models.IoConfig.PortIo, Name: models.IoName, Ip: models.IoConfig.IpIo}

	body, err := json.Marshal(request)
	if err != nil {
		slog.Error("No se pudo crear el cuerpo de la notificación de desconexión", "error", err)
		return
	}

	slog.Warn("INTENTANDO NOTIFICAR DESCONEXIÓN AL KERNEL (de forma asíncrona)...")

	// Lanzamos la llamada de red en una goroutine para NO bloquear la salida.
	// Esto es un "disparar y olvidar".
	go func() {
		_, err := client.DoRequest(models.IoConfig.PortKernel, models.IoConfig.IpKernel, "POST", "kernel/dispositivo-finalizado", body)
		if err != nil {
			slog.Error("La notificación de desconexión al Kernel falló", "error", err)
		} else {
			slog.Info("Notificación de desconexión enviada exitosamente al Kernel.")
		}
	}()
}
