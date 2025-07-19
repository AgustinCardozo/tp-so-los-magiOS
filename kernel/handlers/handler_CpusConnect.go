package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	cpuModel "github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/helpers"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/models"
)

func ConnectCpuHandler() func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		var cpuConnected cpuModel.CpuN
		if err := json.NewDecoder(request.Body).Decode(&cpuConnected); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		kernelCpuInfo := &helpers.CpuInfo{
			Id:     cpuConnected.Id,
			Ip:     cpuConnected.Ip,
			Port:   cpuConnected.Port,
			IsFree: true,
		}

		slog.Debug(fmt.Sprintf("CPU conectada: %v", kernelCpuInfo))
		key := strconv.Itoa(kernelCpuInfo.Id)
		models.ConnectedCpuMap.Set(key, kernelCpuInfo)
		writer.WriteHeader(http.StatusOK)
	}
}
