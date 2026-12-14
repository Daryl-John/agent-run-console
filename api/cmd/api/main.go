// Command api serves the Agent Run Console API.
package main

import (
	"context"
	"errors"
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

// openStore returns the in-memory store when databaseURL is empty, otherwise a
// Postgres store. The error never carries the driver's message: pgx parse and
// connect errors can echo the connection string, password included.
func openStore(ctx context.Context, databaseURL string) (runs.Store, func(), error) {
	if databaseURL == "" {
		return runs.NewMemStore(), func() {}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pg, err := runs.NewPGStore(ctx, databaseURL)
	if err != nil {
		return nil, nil, errors.New("cannot connect to database (DATABASE_URL): check that the URL is valid and the server is reachable")
	}
	return pg, pg.Close, nil
}

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	store, closeStore, err := openStore(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	if _, ok := store.(*runs.MemStore); ok {
		log.Print("store: memory")
	} else {
		log.Print("store: postgres")
	}
	handler := httpapi.New(store)
	log.Printf("agent-run-console api listening on %s", addr)
	err = newServer(addr, handler).ListenAndServe()
	closeStore()
	log.Fatal(err)
}
