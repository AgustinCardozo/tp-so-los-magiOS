package services
import (
	
)

//Levanto IO como cliente

func IoCliente(ip string, puerto int, mensaje string ){

	services.EnviarMensaje(ip, puerto, mensaje) //Envio un mensaje al Kernel
}