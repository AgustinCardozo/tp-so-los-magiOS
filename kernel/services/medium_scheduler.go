package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"

	"log/slog"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
	memoriaModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/memoria/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"
)

func NotifyToMediumScheduler() {
	select {
	case models.NotifyMediumScheduler <- 1:
	default:
	}
}

func MediumTermScheduler() {
	for {
		//Si ambas colas están vacías, vuelve a mirar en otro momento
		<-models.NotifyMediumScheduler
		slog.Debug("Planificador de mediano plazo iniciado.")

		if models.QueueSuspReady.Size() != 0 {
			switch models.KernelConfig.NewAlgorithm {
			case "FIFO":
				slog.Debug("Me meto al plani de mediano plazo FIFO")
				mediumScheduleFIFO()
			case "PMCP":
				slog.Debug("Me meto al plani de mediano plazo PMCP")
				mediumScheduleShortestFirst()
			default:
				slog.Warn("Algoritmo no reconocido, utilizando FIFO por defecto")
				mediumScheduleFIFO()
			}
		}
	}
}

// SWAP OUT. En este momento se debe informar al módulo memoria que debe ser
// movido de memoria principal a disco. Cabe aclarar que en este momento vamos
// a tener más memoria libre en el sistema por lo que se debe verificar si uno o
// más nuevos procesos pueden entrar (tanto de la cola NEW como de SUSP. READY).
func movePrincipalMemoryToSwap() {
	//Armar estructura a enviar
	pcb, err := models.QueueSuspBlocked.Dequeue()
	if err != nil {
		slog.Warn("Intento de swap en cola SuspBlocked vacía", "error", err)
		return
	}
	slog.Debug("Iniciando solicitud para mover el proceso de memoria principal a Disco", "PID", pcb.PID)

	//Conectarse con memoria y enviar PCB
	var request = memoriaModel.PIDRequest{PID: pcb.PID}
	bodyRequest, err := json.Marshal(request)
	if err != nil {
		slog.Error(fmt.Sprintf("Error al pasar a formato json el pcb: %v", err))
		return
	}

	slog.Debug("Enviando PCB a memoria para swap out", "PID", pcb.PID)

	resp, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/swapOut", bodyRequest)
	if err != nil {
		slog.Error("Error enviando el PCB a memoria para swap out", "PID", pcb.PID, "error", err)
		return
	}
	defer resp.Body.Close()

	//Memoria libera espacio, así que nos envía un OK
	if resp.StatusCode == http.StatusOK {
		slog.Debug("Memoria swapeó el proceso y liberó espacio para que entre otro a ready", "PID", pcb.PID)
	} else {
		slog.Warn("Memoria respondió con error al swapear PCB", "PID", pcb.PID, "status", resp.StatusCode)
	}

	//Se intenta desencolar procesos en SuspReady en la rutina normal
}

// Una vez que el proceso llegue a SUSP. READY tendrá el mismo comportamiento,
//
//	es decir, utilizará el mismo algoritmo que la cola NEW teniendo más
//	 prioridad que esta última. De esta manera, ningún proceso que esté
//	  esperando en la cola de NEW podrá ingresar al sistema si hay al
//	   menos un proceso en SUSP. READY.
//
// Devolverá 'true' si el proceso se movió a memoria exitosamente.
func mediumScheduleFIFO() bool {
	if models.QueueSuspReady.Size() == 0 {
		return false
	}
	slog.Debug("Ya entré al algoritmo FIFO en mediano plazo")
	process, _ := models.QueueSuspReady.Get(0)

	// moveSwapToPrincipalMemory debería devolver bool, string (éxito, errorMsg)
	success, _ := moveSwapToPrincipalMemory(process)
	return success
}

func mediumScheduleShortestFirst() bool {
	slog.Debug("Ya entré al algoritmo PMCP en mediano plazo")
	if models.QueueSuspReady.Size() == 0 {
		return false // No hay procesos, no se admitió nada.
	}

	var slice []*models.PCB
	for i := 0; i < models.QueueSuspReady.Size(); i++ {
		value, _ := models.QueueSuspReady.Get(i)
		slice = append(slice, value)
	}

	// Ordenar los procesos por tamaño (ascendente)
	sort.Slice(slice, func(i, j int) bool {
		return slice[i].Size < slice[j].Size
	})

	// El proceso más chico es el primero de la lista ordenada.
	process := slice[0]

	// moveSwapToPrincipalMemory ahora devuelve (bool, string).
	// Capturamos el primer valor (éxito o fallo) y lo retornamos.
	success, _ := moveSwapToPrincipalMemory(process)

	return success
}
func moveSwapToPrincipalMemory(pcb *models.PCB) (bool, string) {
	slog.Debug("Iniciando solicitud para mover el proceso de swap a memoria principal", "PID", pcb.PID)

	// 1. Verificar si hay capacidad en memoria.
	err := CheckUserMemoryCapacity(pcb.PID, pcb.Size)
	if err != nil {
		slog.Warn("Memoria insuficiente para proceso", "PID", pcb.PID, "error", err)
		// No hay espacio, la operación falla, pero el proceso sigue seguro en SuspReady.
		return false, "memoria insuficiente"
	}

	// 2. Preparar la solicitud para el swap-in.
	request := memoriaModel.PIDRequest{PID: pcb.PID}
	bodyRequest, err := json.Marshal(request)
	if err != nil {
		slog.Error("Error al convertir el PCB a JSON", "PID", pcb.PID, "error", err)
		// Fallo interno, retornamos false.
		return false, "error de serialización"
	}

	slog.Debug("Enviando PCB a memoria para swap in", "PID", pcb.PID)

	// 3. Realizar la llamada a memoria para traer el proceso desde SWAP.
	resp, err := client.DoRequest(models.KernelConfig.PortMemory, models.KernelConfig.IpMemory, "POST", "memoria/swapIn", bodyRequest)
	if err != nil {
		slog.Error("Error enviando el PCB a memoria para swap in", "PID", pcb.PID, "error", err)
		// La memoria no respondió, retornamos false. El proceso sigue seguro en SuspReady.
		return false, "error de comunicación con memoria"
	}
	defer resp.Body.Close()

	// 4. Procesar la respuesta de Memoria y AHORA SÍ modificar las colas.
	if resp.StatusCode == http.StatusOK {
		// ÉXITO: Memoria pudo traer el proceso.
		slog.Debug("Memoria des-swapeó el proceso, moviendo a READY", "PID", pcb.PID)

		// Ahora es seguro removerlo de la cola anterior.
		models.QueueSuspReady.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })

		// Transicionarlo y añadirlo a la cola de listos.
		TransitionState(pcb, models.EstadoReady)
		slog.Info(fmt.Sprintf("## PID: %d - Finalizó IO y pasa a READY", pcb.PID))
		AddProcessToReady(pcb)

		return true, "" // Retornamos éxito.

	} else {
		// FALLO: Memoria respondió con un error (ej. no encontró el proceso en SWAP).
		slog.Warn("Memoria respondió con error al des-swapear PCB", "PID", pcb.PID, "status", resp.StatusCode)

		// Lo sacamos de SuspReady para mandarlo a EXIT.
		models.QueueSuspReady.RemoveWhere(func(p *models.PCB) bool { return p.PID == pcb.PID })

		TransitionState(pcb, models.EstadoExit)
		models.QueueExit.Add(pcb)
		slog.Error(fmt.Sprintf("## PID: %d - No encontrado en swap, se manda a finalizar.", pcb.PID))

		return false, "memoria respondió con error" // Retornamos fallo.
	}
}
