package services

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"io"
	"os"
	"fmt"

)

type Mensaje struct {
	Mensaje string `json:"mensaje"`
}


func RecibirMensaje(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	var mensaje Mensaje
	err := decoder.Decode(&mensaje)
	if err != nil {
		log.Printf("Error al decodificar mensaje: %s\n", err.Error())
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Error al decodificar mensaje"))
		return
	}

	log.Println("conexion establecida con ", mensaje.Mensaje)
	
	mensajeR := fmt.Sprintf(" %s", mensaje.Mensaje)

	// Muestro un mensaje de respuesta
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(mensajeR))
}

//server
func ConfigurarLogger() {
	logFile, err := os.OpenFile("serverMemoria.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

//Client
func ConfigurarLogger() {
	logFile, err := os.OpenFile("clientMemoria.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}


func IniciarConfiguracion(filePath string) *models.Config {
	var config *models.Config
	configFile, err := os.Open(filePath)
	if err != nil {
		log.Fatal(err.Error())
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	jsonParser.Decode(&config)

	return config
}

func EnviarMensaje(ip string, puerto int, mensajeTxt string) {
	mensaje := models.Mensaje{Mensaje: mensajeTxt}
	body, err := json.Marshal(mensaje)
	if err != nil {
		log.Printf("error codificando mensaje: %s", err.Error())
	}

	url := fmt.Sprintf("http://%s:%d/mensaje", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando mensaje a ip:%s puerto:%d", ip, puerto)
	}

}