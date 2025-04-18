package main

import (
	 "net/http"
)

func main{

	mux := http.NewServeMux()

	mux.HandleFunc("/mensaje", services.RecibirMensaje)


	err := http.ListenAndServe(":8081", mux)
	if err != nil {
		panic(err)
	}

}