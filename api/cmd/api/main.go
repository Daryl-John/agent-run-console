// Command api serves the Agent Run Console API.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/httpapi"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func newServer(addr string, h http.Handler) *http.Server {
	// No WriteTimeout: it would cut off SSE streams.
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	handler := httpapi.New(runs.NewMemStore())
	log.Printf("agent-run-console api listening on %s", addr)
	log.Fatal(newServer(addr, handler).ListenAndServe())
}
