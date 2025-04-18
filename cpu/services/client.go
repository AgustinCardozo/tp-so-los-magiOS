package services
import (
	
)



func IoCliente(ip string, puerto int, mensaje string ){

	services.EnviarMensaje(ip, puerto, mensaje) 
}