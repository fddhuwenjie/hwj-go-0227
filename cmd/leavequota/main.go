package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/huwenjie/hwj-go-0227/internal/httpapi"
	"github.com/huwenjie/hwj-go-0227/internal/leave"
)

func main() {
	address := os.Getenv("LISTEN_ADDR")
	if address == "" {
		address = ":8080"
	}
	server := &http.Server{
		Addr:              address,
		Handler:           httpapi.New(leave.NewService(nil, nil)),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("休假额度服务监听 %s", address)
	log.Fatal(server.ListenAndServe())
}
