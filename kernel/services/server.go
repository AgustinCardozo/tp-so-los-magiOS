import (
	 "net/http"
	 "server/utils"
)

func main{

	mux := http.NewServeMux()

	mux.HandleFunc("/mensaje", utils.RecibirMensaje)


	err := http.ListenAndServe(":8081", mux)
	if err != nil {
		panic(err)
	}

}