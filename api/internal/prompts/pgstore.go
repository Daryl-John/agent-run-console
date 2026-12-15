package prompts

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// callTimeout bounds every PromptStore call, because the interface has no context.
const callTimeout = 5 * time.Second

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// errDatabase is what callers see for any unexpected database failure. It
// carries no driver text, row data or connection string.
var errDatabase = errors.New("database error")

// PGStore is a Postgres-backed PromptStore. The batches table has no run_ids
// column, so a batch's RunIDs are kept in memory and are lost on restart.
type PGStore struct {
	pool *pgxpool.Pool

	mu     sync.Mutex
	runIDs map[string][]string // by batch id
}

var _ PromptStore = (*PGStore)(nil)

// NewPGStore connects to databaseURL and checks the connection with ctx.
// Errors from this function may echo the URL; callers must not log them raw.
func NewPGStore(ctx context.Context, databaseURL string) (*PGStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &PGStore{pool: pool, runIDs: map[string][]string{}}, nil
}

// Close releases the connection pool.
func (s *PGStore) Close() { s.pool.Close() }

func callCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), callTimeout)
}

// dbErr maps an unexpected database error to a generic one. A data exception
// (SQLSTATE class 22) is the caller's fault and becomes ErrInvalid.
func dbErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		log.Printf("database error: %s: sqlstate %s", op, pgErr.Code)
		if strings.HasPrefix(pgErr.Code, "22") {
			return fmt.Errorf("%w: value not accepted by the database", ErrInvalid)
		}
	} else {
		log.Printf("database error: %s: %T", op, err)
	}
	return errDatabase
}

func scanPrompt(row pgx.Row) (Prompt, error) {
	var p Prompt
	if err := row.Scan(&p.ID, &p.Name, &p.Task, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return Prompt{}, err
	}
	p.CreatedAt, p.UpdatedAt = p.CreatedAt.UTC(), p.UpdatedAt.UTC()
	return p, nil
}

func (s *PGStore) Create(p Prompt) (Prompt, error) {
	p, err := validate(p)
	if err != nil {
		return Prompt{}, err
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	p.ID, p.CreatedAt, p.UpdatedAt = newID(), now, now
	ctx, cancel := callCtx()
	defer cancel()
	_, err = s.pool.Exec(ctx, `INSERT INTO prompts (id, name, task, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5)`, p.ID, p.Name, p.Task, p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return Prompt{}, dbErr("create", err)
	}
	return p, nil
}

func (s *PGStore) Get(id string) (Prompt, error) {
	if !uuidShape.MatchString(id) {
		return Prompt{}, ErrNotFound
	}
	ctx, cancel := callCtx()
	defer cancel()
	p, err := scanPrompt(s.pool.QueryRow(ctx, `SELECT id, name, task, created_at, updated_at
		FROM prompts WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Prompt{}, ErrNotFound
	}
	if err != nil {
		return Prompt{}, dbErr("get", err)
	}
	return p, nil
}

func (s *PGStore) List() ([]Prompt, error) {
	ctx, cancel := callCtx()
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id, name, task, created_at, updated_at
		FROM prompts ORDER BY created_at DESC`)
	if err != nil {
		return nil, dbErr("list", err)
	}
	defer rows.Close()
	out := []Prompt{}
	for rows.Next() {
		p, err := scanPrompt(rows)
		if err != nil {
			return nil, dbErr("list scan", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr("list", err)
	}
	return out, nil
}

func (s *PGStore) Update(id string, p Prompt) (Prompt, error) {
	p, err := validate(p)
	if err != nil {
		return Prompt{}, err
	}
	if !uuidShape.MatchString(id) {
		return Prompt{}, ErrNotFound
	}
	ctx, cancel := callCtx()
	defer cancel()
	updatedAt := time.Now().UTC().Truncate(time.Microsecond)
	got, err := scanPrompt(s.pool.QueryRow(ctx, `UPDATE prompts SET name = $2, task = $3, updated_at = $4
		WHERE id = $1 RETURNING id, name, task, created_at, updated_at`, id, p.Name, p.Task, updatedAt))
	if errors.Is(err, pgx.ErrNoRows) {
		return Prompt{}, ErrNotFound
	}
	if err != nil {
		return Prompt{}, dbErr("update", err)
	}
	return got, nil
}

func (s *PGStore) Delete(id string) error {
	if !uuidShape.MatchString(id) {
		return ErrNotFound
	}
	ctx, cancel := callCtx()
	defer cancel()
	tag, err := s.pool.Exec(ctx, `DELETE FROM prompts WHERE id = $1`, id)
	if err != nil {
		return dbErr("delete", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PGStore) CreateBatch(promptID string, runIDs []string) (Batch, error) {
	if !uuidShape.MatchString(promptID) {
		return Batch{}, ErrNotFound
	}
	b := Batch{ID: newID(), PromptID: promptID, RunIDs: append([]string{}, runIDs...), CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	ctx, cancel := callCtx()
	defer cancel()
	_, err := s.pool.Exec(ctx, `INSERT INTO batches (id, prompt_id, created_at) VALUES ($1, $2, $3)`,
		b.ID, b.PromptID, b.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // prompt missing or deleted concurrently
		return Batch{}, ErrNotFound
	}
	if err != nil {
		return Batch{}, dbErr("create batch", err)
	}
	s.mu.Lock()
	s.runIDs[b.ID] = append([]string{}, runIDs...)
	s.mu.Unlock()
	return b, nil
}

func (s *PGStore) ListBatches(promptID string) ([]Batch, error) {
	if !uuidShape.MatchString(promptID) {
		return nil, ErrNotFound
	}
	ctx, cancel := callCtx()
	defer cancel()
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM prompts WHERE id = $1)`, promptID).Scan(&exists); err != nil {
		return nil, dbErr("list batches exists", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT id, prompt_id, created_at FROM batches
		WHERE prompt_id = $1 ORDER BY created_at DESC`, promptID)
	if err != nil {
		return nil, dbErr("list batches", err)
	}
	defer rows.Close()
	out := []Batch{}
	for rows.Next() {
		var b Batch
		if err := rows.Scan(&b.ID, &b.PromptID, &b.CreatedAt); err != nil {
			return nil, dbErr("list batches scan", err)
		}
		b.CreatedAt = b.CreatedAt.UTC()
		s.mu.Lock()
		b.RunIDs = append([]string{}, s.runIDs[b.ID]...)
		s.mu.Unlock()
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr("list batches", err)
	}
	return out, nil
}
