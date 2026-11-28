package main

import (
	"context"
	"log"
	"net"
	"os"

	"github.com/Glide28/go_hw_09/ledger"
	ledgerrpc "github.com/Glide28/go_hw_09/ledger/rpc"
	"google.golang.org/grpc"
)

func main() {
	secret := os.Getenv("LEDGER_SHARED_SECRET")
	if len(secret) < 24 {
		log.Fatal("LEDGER_SHARED_SECRET must contain at least 24 characters")
	}
	service, closeFn, err := ledger.OpenService(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer closeFn()
	address := os.Getenv("LEDGER_LISTEN_ADDR")
	if address == "" {
		address = "127.0.0.1:9090"
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		log.Fatal(err)
	}
	server := grpc.NewServer()
	ledgerrpc.Register(server, service, secret)
	log.Printf("Ledger gRPC server is listening on %s", address)
	if err := server.Serve(listener); err != nil {
		log.Fatal(err)
	}
}
