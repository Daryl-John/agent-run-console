// Command api serves the Agent Run Console API.
package main

import (
	"log"
	"net/http"
	"os"

	"github.com/Daryl-John/agent-run-console/api/internal/httpapi"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	handler := httpapi.New(runs.NewMemStore())
	log.Printf("agent-run-console api listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, handler))
}
