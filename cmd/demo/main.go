package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhook", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		case "fail":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "slow":
			time.Sleep(20 * time.Second)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
		slog.Info("received webhook", "delivery_id", r.Header.Get("X-Knoxa-Delivery-ID"), "mode", r.URL.Query().Get("mode"))
	})
	server := &http.Server{Addr: ":8081", Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	if err := server.ListenAndServe(); err != nil {
		slog.Error("demo stopped", "error", err)
		os.Exit(1)
	}
}
