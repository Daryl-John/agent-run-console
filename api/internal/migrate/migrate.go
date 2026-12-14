// Package migrate applies the SQL files in a directory to Postgres in order and
// records each applied version in schema_migrations.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// baselineVersion is the only migration that predates the runner. Databases
// created by the old initdb mount or by hand already have it.
const baselineVersion = "001_init"

// Apply applies every dir/*.sql not yet recorded in schema_migrations, in
// filename order, each in its own transaction. A database that has the runs
// table but no recorded versions gets 001_init recorded without running it.
// Errors name the version and the SQLSTATE only: driver messages can echo
// connection details or row data.
func Apply(ctx context.Context, conn *pgx.Conn, dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil || len(files) == 0 {
		return errors.New("no migration files found in " + dir)
	}
	sort.Strings(files)

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("schema_migrations: %s", describe(err))
	}

	applied := map[string]bool{}
	rows, err := conn.Query(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("schema_migrations: %s", describe(err))
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return fmt.Errorf("schema_migrations: %s", describe(err))
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("schema_migrations: %s", describe(err))
	}

	if len(applied) == 0 {
		var hasRuns bool
		if err := conn.QueryRow(ctx, "SELECT to_regclass('runs') IS NOT NULL").Scan(&hasRuns); err != nil {
			return fmt.Errorf("baseline check: %s", describe(err))
		}
		if hasRuns {
			if _, err := conn.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", baselineVersion); err != nil {
				return fmt.Errorf("%s: %s", baselineVersion, describe(err))
			}
			applied[baselineVersion] = true
			log.Printf("migrate: baselined %s", baselineVersion)
		}
	}

	for _, f := range files {
		version := strings.TrimSuffix(filepath.Base(f), ".sql")
		if applied[version] {
			continue
		}
		body, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("%s: cannot read file", version)
		}
		if err := applyOne(ctx, conn, version, string(body)); err != nil {
			return fmt.Errorf("%s: %s", version, describe(err))
		}
		log.Printf("migrate: applied %s", version)
	}
	return nil
}

func applyOne(ctx context.Context, conn *pgx.Conn, version, body string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, body); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// describe returns the SQLSTATE for a database error and a generic phrase
// otherwise, never the driver's message.
func describe(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return "sqlstate " + pgErr.Code
	}
	return "database error"
}
