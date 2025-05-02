package services

import (
	"encoding/json"
	"fmt"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/io/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
	"log/slog"
	"time"
)

// 
type IOService struct {
	Logger *log.Logger
}
func newIOService(Logger *log.Logger) *IOService{
	return &IOService{Logger: logger}
}
func (s *IOService) ProcesarIO(pid int, tiempo int) {
	s.Logger.Printf("## PID: %d - Inicio de IO - Tiempo: %d", pid, tiempo)
	time.Sleep(time.Duration(tiempo) * time.Millisecond)
	s.Logger.Printf("## PID: %d - Fin de IO", pid)
}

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
}

func Sleep(pid int, suspensionTime int) {
	slog.Debug(fmt.Sprintf("[%d] zzzzzzzzzz", pid))
	time.Sleep(time.Duration(suspensionTime) * time.Millisecond) //TODO: es necesario multiplicar por time.Millisecond
	slog.Debug("quién me desperto?? (mirada que juzga)")
}
