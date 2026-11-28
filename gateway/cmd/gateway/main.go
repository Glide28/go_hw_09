package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/Glide28/go_hw_09/gateway/internal/api"
	"github.com/Glide28/go_hw_09/ledger"
	ledgerrpc "github.com/Glide28/go_hw_09/ledger/rpc"
)

func main() {
	ctx := context.Background()
	databaseURL, secret := os.Getenv("DATABASE_URL"), os.Getenv("JWT_SECRET")
	if databaseURL == "" || len(secret) < 24 {
		log.Fatal("DATABASE_URL and JWT_SECRET (at least 24 characters) are required")
	}
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	db, dbErr := api.OpenAccountStore(startup, databaseURL)
	cancel()
	if dbErr != nil {
		log.Fatalf("open account store: %v", dbErr)
	}
	defer db.Close()
	var application ledger.Service
	var closeFn func()
	var err error
	if address := os.Getenv("LEDGER_GRPC_ADDR"); address != "" {
		client, dialErr := ledgerrpc.Dial(address, os.Getenv("LEDGER_SHARED_SECRET"))
		if dialErr != nil {
			log.Fatal(dialErr)
		}
		application = client
		closeFn = func() { _ = client.Close() }
		log.Printf("Gateway uses Ledger gRPC service at %s", address)
	} else {
		application, closeFn, err = ledger.OpenService(ctx)
		if err != nil {
			log.Fatal(err)
		}
		log.Println("Gateway uses embedded Ledger service")
	}
	defer closeFn()

	handler := api.NewHandler(application, db, secret)
	log.Println("Gateway is listening on http://localhost:8080")
	if err := http.ListenAndServe(":8080", handler); err != nil {
		log.Fatal(err)
	}
}
