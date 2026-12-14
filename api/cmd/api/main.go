// Command api serves the Agent Run Console API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Daryl-John/agent-run-console/api/internal/httpapi"
	"github.com/Daryl-John/agent-run-console/api/internal/migrate"
	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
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

// openStores returns the in-memory stores when databaseURL is empty, otherwise
// Postgres stores for runs and prompts, after applying pending migrations. The
// error never carries the driver's message: pgx parse and connect errors can
// echo the connection string, password included.
func openStores(ctx context.Context, databaseURL string) (runs.Store, prompts.PromptStore, func(), error) {
	if databaseURL == "" {
		return runs.NewMemStore(), prompts.NewMemStore(), func() {}, nil
	}
	if err := migrateDatabase(ctx, databaseURL); err != nil {
		return nil, nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	errConnect := errors.New("cannot connect to database (DATABASE_URL): check that the URL is valid and the server is reachable")
	pg, err := runs.NewPGStore(ctx, databaseURL)
	if err != nil {
		return nil, nil, nil, errConnect
	}
	pps, err := prompts.NewPGStore(ctx, databaseURL)
	if err != nil {
		pg.Close()
		return nil, nil, nil, errConnect
	}
	return pg, pps, func() { pg.Close(); pps.Close() }, nil
}

// migrationsDir is relative to the working directory, which is api/.
const migrationsDir = "../db/migrations"

// migrateDatabase applies pending migrations on a short-lived connection, so the
// store's pool stays untouched. Like openStores, its errors carry no driver text.
func migrateDatabase(ctx context.Context, databaseURL string) error {
	connectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(connectCtx, databaseURL)
	if err != nil {
		return errors.New("cannot connect to database (DATABASE_URL): check that the URL is valid and the server is reachable")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	migrateCtx, cancelMigrate := context.WithTimeout(ctx, 60*time.Second)
	defer cancelMigrate()
	if err := migrate.Apply(migrateCtx, conn, migrationsDir); err != nil {
		return fmt.Errorf("migrations failed: %w", err)
	}
	return nil
}

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	store, promptStore, closeStore, err := openStores(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	if _, ok := store.(*runs.MemStore); ok {
		log.Print("store: memory")
	} else {
		log.Print("store: postgres")
	}
	handler := httpapi.New(store, promptStore)
	log.Printf("agent-run-console api listening on %s", addr)
	err = newServer(addr, handler).ListenAndServe()
	closeStore()
	log.Fatal(err)
}
