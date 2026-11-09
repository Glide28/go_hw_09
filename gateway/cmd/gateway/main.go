package main

import (
	"context"
	"log"
	"net/http"

	"github.com/Glide28/go_hw_09/gateway/internal/api"
	"github.com/Glide28/go_hw_09/ledger"
)

func main() {
	ctx := context.Background()
	application, closeFn, err := ledger.OpenService(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer closeFn()
	log.Println("Ledger service initialized")

	handler := api.NewHandler(application)
	log.Println("Gateway is listening on http://localhost:8080")
	if err := http.ListenAndServe(":8080", handler); err != nil {
		log.Fatal(err)
	}
}
