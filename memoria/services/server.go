package main

import (
	"net/http"
)

func main{

   mux := http.NewServeMux()

   mux.HandleFunc("/mensaje", services.RecibirMensaje)


   err := http.ListenAndServe(":8082", mux)
   if err != nil {
	   panic(err)
   }

}
