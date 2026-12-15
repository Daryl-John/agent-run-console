package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func TestNewServerTimeouts(t *testing.T) {
	srv := newServer(":0", http.NewServeMux())
	if srv.ReadHeaderTimeout == 0 || srv.ReadTimeout == 0 || srv.IdleTimeout == 0 {
		t.Fatalf("timeouts must be set: %+v", srv)
	}
	if srv.WriteTimeout != 0 {
		t.Fatalf("WriteTimeout must be 0 so SSE stays open, got %v", srv.WriteTimeout)
	}
}

func TestOpenStoreEmptyURLIsMemory(t *testing.T) {
	store, promptStore, closeStore, err := openStores(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore()
	if _, ok := store.(*runs.MemStore); !ok {
		t.Fatalf("want *runs.MemStore, got %T", store)
	}
	if _, ok := promptStore.(*prompts.MemStore); !ok {
		t.Fatalf("want *prompts.MemStore, got %T", promptStore)
	}
}

func TestOpenStoreErrorsDoNotLeakPassword(t *testing.T) {
	for name, url := range map[string]string{
		"unreachable": "postgres://u:hunter2xyz@127.0.0.1:1/x",
		"malformed":   "postgres://u:hunter2xyz@127.0.0.1:notaport/x",
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, _, _, err := openStores(context.Background(), url)
			if err == nil {
				t.Fatal("want an error")
			}
			if time.Since(start) > 8*time.Second {
				t.Fatalf("took too long: %v", time.Since(start))
			}
			if strings.Contains(err.Error(), "hunter2xyz") {
				t.Fatalf("error leaks the password: %v", err)
			}
		})
	}
}

// The connect-plus-migrate path must stay within the same time bound and keep
// the password out of its errors.
func TestMigrateDatabaseErrorsDoNotLeakPassword(t *testing.T) {
	start := time.Now()
	err := migrateDatabase(context.Background(), "postgres://u:hunter2xyz@127.0.0.1:1/x")
	if err == nil {
		t.Fatal("want an error")
	}
	if time.Since(start) > 8*time.Second {
		t.Fatalf("took too long: %v", time.Since(start))
	}
	if strings.Contains(err.Error(), "hunter2xyz") {
		t.Fatalf("error leaks the password: %v", err)
	}
}

func TestListenAddr(t *testing.T) {
	for _, c := range []struct{ env, want string }{
		{"", "127.0.0.1:8080"},
		{":8080", ":8080"},
		{"0.0.0.0:9000", "0.0.0.0:9000"},
	} {
		if got := listenAddr(c.env); got != c.want {
			t.Errorf("listenAddr(%q) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestBaseURLDefaultListenAddr(t *testing.T) {
	if got := baseURL(listenAddr("")); got != "http://127.0.0.1:8080" {
		t.Fatalf("got %q", got)
	}
}

func TestLaunchToken(t *testing.T) {
	tok, configured, err := launchToken("  abc  ")
	if err != nil || tok != "abc" || !configured {
		t.Fatalf("set value: %q %v %v", tok, configured, err)
	}
	seen := map[string]bool{}
	for _, env := range []string{"", "   ", "\t\n"} {
		tok, configured, err := launchToken(env)
		if err != nil || configured || len(tok) < 32 {
			t.Fatalf("env %q: %q %v %v", env, tok, configured, err)
		}
		if seen[tok] {
			t.Fatalf("generated token repeated: %q", tok)
		}
		seen[tok] = true
	}
}
