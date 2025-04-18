package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
)

func EnviarMensaje(ip string, puerto int, mensajeTxt string) {
	mensaje := models.Mensaje{Mensaje: mensajeTxt} //Creo una estructura con el mensaje
	
	//Codifico a JSON
	body, err := json.Marshal(mensaje)
	if err != nil {
		log.Printf("error codificando mensaje: %s", err.Error())
	}
	//URL destino
	url := fmt.Sprintf("http://%s:%d/mensaje", ip, puerto)

	//Envio Post con Json al servidor
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando mensaje a ip:%s puerto:%d", ip, puerto)
	}
	//Cierro el body y leo el contenido de la respuesta
	defer resp.body.Close()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil{
		log.Printf("error leyendo body de la respuesta: %s", err.Error())
		return
		}	

	//Muestro la respuesta recibida	
	log.Printf(" %s", string(bodyBytes))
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

func ConfigurarLogger() {
	logFile, err := os.OpenFile("cpuClient.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
		
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}
