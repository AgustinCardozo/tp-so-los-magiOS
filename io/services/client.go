import (
	"log"
)

func main (){

		models.ClientConfig = services.IniciarConfiguracion("configs/io.json")
		if models.ClientConfig == nil {
	
			log.Fatalf("No se pudo cargar la configuración")
		
		}
	
		services.EnviarMensaje(models.ClientConfig.IpKernel, models.ClientConfig.PortKernel, models.ClientConfig.Mensaje)
	
	}







}