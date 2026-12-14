package runs

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// testDatabaseURL returns TEST_DATABASE_URL. When it is unset, the test skips,
// or fails if REQUIRE_POSTGRES_TESTS=1 (CI), so the Postgres tests cannot silently not run.
func testDatabaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		const msg = "TEST_DATABASE_URL is not set; see the README for how to run the Postgres tests"
		if os.Getenv("REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal(msg + ", and REQUIRE_POSTGRES_TESTS=1 forbids skipping")
		}
		t.Skip(msg)
	}
	return url
}

// newTestPGStore returns a PGStore on a throwaway schema that it drops on cleanup.
func newTestPGStore(t *testing.T) Store {
	t.Helper()
	url := testDatabaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal("connect to TEST_DATABASE_URL failed") // never include err: it can echo the password
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	schema := pgx.Identifier{"test_" + hex.EncodeToString(b)}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(cctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
		admin.Close(cctx)
	})

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("parse TEST_DATABASE_URL failed")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("open connection pool failed")
	}
	t.Cleanup(pool.Close) // runs before the schema is dropped

	files, err := filepath.Glob("../../../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, f := range files { // Glob returns them sorted by name
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
	}
	return &PGStore{pool: pool, fan: newFanout()}
}

func TestPGStore(t *testing.T) {
	testDatabaseURL(t)
	runStoreSuite(t, newTestPGStore)
}

func TestPGStoreNulInInputIsInvalid(t *testing.T) {
	s := newTestPGStore(t)
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	r := mustCreate(t, s, Run{Task: "t", Model: "m"})
	_, err := s.AppendStep(r.ID, Step{Kind: "tool", Name: "n", Input: json.RawMessage(`"a\u0000b"`)})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	if strings.Contains(err.Error(), "u0000") || strings.Contains(buf.String(), "u0000") {
		t.Fatalf("error and log must not echo the input: %v %q", err, buf.String())
	}
	got, _ := s.Get(r.ID)
	if len(got.Steps) != 0 {
		t.Fatalf("failed append must not leave a step: %+v", got.Steps)
	}
	if st, err := s.AppendStep(r.ID, Step{Kind: "tool", Name: "n"}); err != nil || st.Seq != 1 {
		t.Fatalf("next append should still be seq 1: %+v %v", st, err)
	}
}
