package migrate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const realMigrations = "../../../db/migrations"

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

// newTestConn returns a connection whose search_path is a throwaway schema,
// dropped on cleanup.
func newTestConn(t *testing.T) *pgx.Conn {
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

	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal("parse TEST_DATABASE_URL failed")
	}
	cfg.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("open test connection failed")
	}
	t.Cleanup(func() { conn.Close(context.Background()) }) // runs before the schema is dropped
	return conn
}

func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func versions(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	rows, err := conn.Query(ctxT(t), "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func tableExists(t *testing.T, conn *pgx.Conn, name string) bool {
	t.Helper()
	var ok bool
	if err := conn.QueryRow(ctxT(t), "SELECT to_regclass($1) IS NOT NULL", name).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestApplyFresh(t *testing.T) {
	conn := newTestConn(t)
	if err := Apply(ctxT(t), conn, realMigrations); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"runs", "steps"} {
		if !tableExists(t, conn, tbl) {
			t.Errorf("table %s missing", tbl)
		}
	}
	if got := versions(t, conn); !reflect.DeepEqual(got, []string{"001_init", "002_prompts", "003_batch_run_ids"}) {
		t.Fatalf("versions = %v", got)
	}
}

func TestApplyTwiceIsNoOp(t *testing.T) {
	conn := newTestConn(t)
	if err := Apply(ctxT(t), conn, realMigrations); err != nil {
		t.Fatal(err)
	}
	before := versions(t, conn)
	if err := Apply(ctxT(t), conn, realMigrations); err != nil {
		t.Fatal(err)
	}
	if got := versions(t, conn); !reflect.DeepEqual(got, before) {
		t.Fatalf("versions changed: %v -> %v", before, got)
	}
}

func TestApplyOrder(t *testing.T) {
	conn := newTestConn(t)
	dir := writeFiles(t, map[string]string{
		"001_a.sql": "CREATE TABLE a (id int)",
		"002_b.sql": "ALTER TABLE a ADD COLUMN b int",
		"010_c.sql": "ALTER TABLE a ADD COLUMN c int; INSERT INTO a (b, c) VALUES (1, 2)",
	})
	if err := Apply(ctxT(t), conn, dir); err != nil {
		t.Fatal(err)
	}
	if got := versions(t, conn); !reflect.DeepEqual(got, []string{"001_a", "002_b", "010_c"}) {
		t.Fatalf("versions = %v", got)
	}
}

func TestApplyBaseline(t *testing.T) {
	conn := newTestConn(t)
	sql, err := os.ReadFile(filepath.Join(realMigrations, "001_init.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctxT(t), string(sql)); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctxT(t), conn, realMigrations); err != nil {
		t.Fatal(err)
	}
	if got := versions(t, conn); !reflect.DeepEqual(got, []string{"001_init", "002_prompts", "003_batch_run_ids"}) {
		t.Fatalf("versions = %v", got)
	}
}

func TestApplyFailureRollsBack(t *testing.T) {
	conn := newTestConn(t)
	dir := writeFiles(t, map[string]string{
		"001_a.sql": "CREATE TABLE a (id int)",
		"002_b.sql": "CREATE TABLE b (id int); SELECT 1/0",
		"003_c.sql": "CREATE TABLE c (id int)",
	})
	err := Apply(ctxT(t), conn, dir)
	if err == nil {
		t.Fatal("want an error")
	}
	if want := "002_b: sqlstate 22012"; err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
	if got := versions(t, conn); !reflect.DeepEqual(got, []string{"001_a"}) {
		t.Fatalf("versions = %v", got)
	}
	if tableExists(t, conn, "b") {
		t.Error("partial object b survived the rollback")
	}
	if tableExists(t, conn, "c") {
		t.Error("later migration c was attempted")
	}
}

func TestApplyMissingOrEmptyDir(t *testing.T) {
	conn := newTestConn(t)
	if err := Apply(ctxT(t), conn, filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("missing dir: want an error")
	}
	if err := Apply(ctxT(t), conn, t.TempDir()); err == nil {
		t.Error("empty dir: want an error")
	}
	if tableExists(t, conn, "schema_migrations") {
		t.Error("nothing should be applied, but schema_migrations was created")
	}
}

func TestPromptsSchema(t *testing.T) {
	conn := newTestConn(t)
	ctx := ctxT(t)
	if err := Apply(ctx, conn, realMigrations); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"prompts", "batches"} {
		if !tableExists(t, conn, tbl) {
			t.Errorf("table %s missing", tbl)
		}
	}
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'runs' AND column_name = 'batch_id'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("runs.batch_id missing: n=%d err=%v", n, err)
	}
	const promptID = "11111111-1111-4111-8111-111111111111"
	const batchID = "22222222-2222-4222-8222-222222222222"
	const runID = "33333333-3333-4333-8333-333333333333"
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO prompts (id, name, task) VALUES ($1, 'n', 't')", []any{promptID}},
		{"INSERT INTO batches (id, prompt_id) VALUES ($1, $2)", []any{batchID, promptID}},
		{"INSERT INTO runs (id, task, model, batch_id) VALUES ($1, 't', 'm', $2)", []any{runID, batchID}},
		{"DELETE FROM prompts WHERE id = $1", []any{promptID}},
	} {
		if _, err := conn.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM batches WHERE id = $1", batchID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("batch not cascaded: n=%d err=%v", n, err)
	}
	var batch *string
	if err := conn.QueryRow(ctx, "SELECT batch_id FROM runs WHERE id = $1", runID).Scan(&batch); err != nil {
		t.Fatalf("run missing after prompt delete: %v", err)
	}
	if batch != nil {
		t.Fatalf("batch_id = %v, want NULL", *batch)
	}
}
