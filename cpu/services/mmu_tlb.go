package services

import (
	"log/slog"
	"encoding/json"
	
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/cpu/models"
	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/utils/web/client"

)

func RequestMemoryConfig() error {
	resp, err := client.DoRequest(models.CpuConfig.PortMemory, models.CpuConfig.IpMemory, "GET", "config/memoria")
	if err != nil {
		slog.Error("Error solicitando configuración de Memoria")
		return err
	}

	var config models.MemoryConfig
	if err := json.NewDecoder(resp.Body).Decode(&config); err != nil {
		slog.Error("Error decodificando configuración de Memoria")
		return err
	}

	models.MemConfig = &config
	slog.Debug("MemConfig cargada", slog.Any("config", models.MemConfig))
	return nil
}

func TranslateAddress(logicalAddress int) int{
	pageSize := models.MemConfig.PageSize
	entriesPerPage := models.MemConfig.EntriesPerPage
	numLevels := models.MemConfig.NumberOfLevels

	pageNumber := logicalAddress / pageSize
	offset := logicalAddress % pageSize

	var entries []int
	for level := 1; level <= numLevels; level++ {
		entry := (pageNumber / intPow(entriesPerPage, numLevels - level)) % entriesPerPage
		entries = append(entries, entry)
	}

	// Por ahora se simula la obtención del frame (marco) de la memoria
	frame := RequestMemoryFrame(entries)

	// Dirección física final
	physicalAddress := frame*pageSize + offset

	return physicalAddress
}

func RequestMemoryFrame (entries []int) int{
	return 1
}

func intPow(base, exp int) int {
	result := 1
	for exp > 0 {
		result *= base
		exp--
	}
	return result
}