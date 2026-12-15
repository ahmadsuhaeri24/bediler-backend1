package main

import (
	"log"
	"net/http"
	"os"

	backend "marketplace-backend/internal/backend"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Fatal(http.ListenAndServe(":"+port, http.HandlerFunc(backend.Serve)))
}
