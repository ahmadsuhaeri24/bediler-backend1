package main

import (
	"log"
	"net/http"
	"os"

	backend "marketplace-backend/api"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Fatal(http.ListenAndServe(":"+port, http.HandlerFunc(backend.Handler)))
}
