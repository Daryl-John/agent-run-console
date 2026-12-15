package prompts

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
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

// newTestSchema creates a throwaway schema, applies the migrations in it and
// returns a function that opens a new pool on it. The schema is dropped on cleanup.
func newTestSchema(t *testing.T) func() *PGStore {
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
	open := func() *PGStore {
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal("open connection pool failed")
		}
		t.Cleanup(pool.Close) // runs before the schema is dropped
		return &PGStore{pool: pool}
	}

	files, err := filepath.Glob("../../../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	s := open()
	for _, f := range files { // Glob returns them sorted by name
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
	}
	return open
}

// newTestPGStore returns a PGStore on a throwaway schema.
func newTestPGStore(t *testing.T) PromptStore {
	t.Helper()
	return newTestSchema(t)()
}

func TestPGStore(t *testing.T) {
	testDatabaseURL(t)
	promptStoreSuite(t, newTestPGStore)
}

func TestPGStoreSurvivesReopen(t *testing.T) {
	open := newTestSchema(t)
	s1 := open()
	p, err := s1.Create(Prompt{Name: "n", Task: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if p, err = s1.Update(p.ID, Prompt{Name: "n2", Task: "t2"}); err != nil {
		t.Fatal(err)
	}
	b1, err := s1.CreateBatch(p.ID, []string{"r2", "r1"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	b2, err := s1.CreateBatch(p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	s1.Close()

	s2 := open()
	got, err := s2.Get(p.ID)
	if err != nil || got != p {
		t.Fatalf("Get = %+v, %v; want %+v", got, err, p)
	}
	list, err := s2.List()
	if err != nil || len(list) != 1 || list[0] != p {
		t.Fatalf("List = %+v, %v", list, err)
	}
	batches, err := s2.ListBatches(p.ID)
	if want := []Batch{b2, b1}; err != nil || !reflect.DeepEqual(batches, want) {
		t.Fatalf("ListBatches = %+v, %v; want %+v", batches, err, want)
	}
	if batches[0].RunIDs == nil || len(batches[0].RunIDs) != 0 {
		t.Fatalf("empty batch RunIDs = %#v, want non-nil empty", batches[0].RunIDs)
	}
}

func TestPGStoreNulInInputIsInvalid(t *testing.T) {
	s := newTestPGStore(t)
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	check := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: want ErrInvalid, got %v", what, err)
		}
		if strings.Contains(err.Error(), "nulname") || strings.Contains(err.Error(), "nultask") || strings.Contains(buf.String(), "nulname") || strings.Contains(buf.String(), "nultask") {
			t.Fatalf("%s: error and log must not echo the input: %v %q", what, err, buf.String())
		}
	}
	for _, bad := range []Prompt{{Name: "nulname\x00", Task: "t"}, {Name: "n", Task: "nultask\x00"}} {
		_, err := s.Create(bad)
		check("Create", err)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Fatalf("failed Create must not write a row: %+v", list)
	}

	p, err := s.Create(Prompt{Name: "n", Task: "t"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Prompt{{Name: "nulname\x00", Task: "t"}, {Name: "n", Task: "nultask\x00"}} {
		_, err := s.Update(p.ID, bad)
		check("Update", err)
	}
	if got, _ := s.Get(p.ID); got != p {
		t.Fatalf("failed Update must not change the row: %+v", got)
	}
}
