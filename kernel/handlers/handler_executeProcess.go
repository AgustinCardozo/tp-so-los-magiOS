package handlers

import (
	"net/http"

	"github.com/sisoputnfrba/tp-2025-1c-Los-magiOS/kernel/services"
)

func ExecuteProcessHandler(resp http.ResponseWriter, req *http.Request) {

	services.NotifyToReady()

	resp.WriteHeader(http.StatusOK)
}
