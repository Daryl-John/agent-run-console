// Command api serves the Agent Run Console API.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Daryl-John/agent-run-console/api/internal/httpapi"
	"github.com/Daryl-John/agent-run-console/api/internal/launch"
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

// listenAddr is the API listen address: env when set, otherwise loopback only.
func listenAddr(env string) string {
	if env == "" {
		return "127.0.0.1:8080"
	}
	return env
}

func main() {
	addr := listenAddr(os.Getenv("ADDR"))
	store, promptStore, closeStore, err := openStores(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	if _, ok := store.(*runs.MemStore); ok {
		log.Print("store: memory")
	} else {
		log.Print("store: postgres")
	}
	launcher := launch.New(store)
	launcher.OllamaModels = splitList(os.Getenv("CONSOLE_OLLAMA_MODELS"))
	launcher.OpenRouterModels = splitList(os.Getenv("CONSOLE_OPENROUTER_MODELS"))
	launcher.OpenRouterKeySet = os.Getenv("OPENROUTER_API_KEY") != ""
	launcher.ClaudeCode = os.Getenv("CONSOLE_CLAUDE_CODE") == "1"
	launcher.CodexEnabled = os.Getenv("CONSOLE_ENABLE_CODEX") == "1"
	launcher.BaseURL = baseURL(addr)
	launcher.LaunchToken, launcher.LaunchTokenConfigured, err = launchToken(os.Getenv("CONSOLE_LAUNCH_TOKEN"))
	if err != nil {
		log.Fatal("cannot generate launch token")
	}
	if launcher.LaunchTokenConfigured {
		log.Print("launch token: configured")
	} else {
		log.Print("launch token: not set, agent-CLI launches disabled")
	}
	handler := httpapi.New(store, promptStore, launcher)
	srv := newServer(addr, handler)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("agent-run-console api listening on %s", addr)
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case err = <-errc:
	case <-ctx.Done():
		log.Print("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(shutdownCtx)
		cancel()
		err = nil
	}
	launcher.Shutdown(context.Background())
	closeStore()
	if err != nil {
		log.Fatal(err)
	}
}

// splitList splits a comma-separated list, trimming entries and dropping empty ones.
func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// baseURL is the address launched runners use to reach this API: loopback on
// the port from addr.
func baseURL(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		port = "8080"
	}
	return "http://127.0.0.1:" + port
}

// launchToken returns the launch token from env, trimmed. An empty value means
// unset: it returns a random token and configured=false. The caller must never
// log the token.
func launchToken(env string) (token string, configured bool, err error) {
	if t := strings.TrimSpace(env); t != "" {
		return t, true, nil
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(b), false, nil
}
