package runs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// callTimeout bounds every Store call, because the interface has no context.
const callTimeout = 5 * time.Second

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// errDatabase is what callers see for any unexpected database failure. It
// carries no driver text, row data or connection string.
var errDatabase = errors.New("database error")

// PGStore is a Postgres-backed Store. SSE fan-out stays in this process.
type PGStore struct {
	pool *pgxpool.Pool
	fan  *fanout
}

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
	return &PGStore{pool: pool, fan: newFanout()}, nil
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

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullIfEmptyJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return []byte(b)
}

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.Task, &r.Source, &r.Model, &r.Status, &r.Repo, &r.Branch, &r.StartedAt, &r.EndedAt, &r.EvalResult)
	if err != nil {
		return Run{}, err
	}
	r.StartedAt = r.StartedAt.UTC()
	if r.EndedAt != nil {
		t := r.EndedAt.UTC()
		r.EndedAt = &t
	}
	return r, nil
}

func (s *PGStore) steps(ctx context.Context, id string) ([]Step, error) {
	rows, err := s.pool.Query(ctx, `SELECT seq, kind, name, input, output, latency_ms, tokens_in, tokens_out, COALESCE(error, '')
		FROM steps WHERE run_id = $1 ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Step
	for rows.Next() {
		var st Step
		var in, outp []byte
		if err := rows.Scan(&st.Seq, &st.Kind, &st.Name, &in, &outp, &st.LatencyMS, &st.TokensIn, &st.TokensOut, &st.Error); err != nil {
			return nil, err
		}
		st.Input, st.Output = in, outp
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *PGStore) Create(r Run) (Run, error) {
	r, err := validateCreate(r)
	if err != nil {
		return Run{}, err
	}
	r.ID = newID()
	r.Status = "running"
	r.StartedAt = time.Now().UTC().Truncate(time.Microsecond)
	r.Steps = nil
	ctx, cancel := callCtx()
	defer cancel()
	_, err = s.pool.Exec(ctx, `INSERT INTO runs (id, task, source, model, status, repo, branch, started_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		r.ID, r.Task, r.Source, r.Model, r.Status, nullIfEmpty(r.Repo), nullIfEmpty(r.Branch), r.StartedAt)
	if err != nil {
		return Run{}, dbErr("create", err)
	}
	return r, nil
}

func (s *PGStore) Get(id string) (Run, error) {
	if !uuidShape.MatchString(id) {
		return Run{}, ErrNotFound
	}
	ctx, cancel := callCtx()
	defer cancel()
	r, err := scanRun(s.pool.QueryRow(ctx, `SELECT id, task, source, model, status, COALESCE(repo, ''), COALESCE(branch, ''), started_at, ended_at, COALESCE(eval_result, '')
		FROM runs WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, dbErr("get", err)
	}
	if r.Steps, err = s.steps(ctx, id); err != nil {
		return Run{}, dbErr("get steps", err)
	}
	return r, nil
}

func (s *PGStore) List(source string) ([]Run, error) {
	ctx, cancel := callCtx()
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id, task, source, model, status, COALESCE(repo, ''), COALESCE(branch, ''), started_at, ended_at, COALESCE(eval_result, '')
		FROM runs WHERE ($1 = '' OR source = $1) ORDER BY started_at DESC`, source)
	if err != nil {
		return nil, dbErr("list", err)
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, dbErr("list scan", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr("list", err)
	}
	return out, nil
}

func (s *PGStore) AppendStep(id string, st Step) (Step, error) {
	if err := validateStep(st); err != nil {
		return Step{}, err
	}
	if !uuidShape.MatchString(id) {
		return Step{}, ErrNotFound
	}
	ctx, cancel := callCtx()
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Step{}, dbErr("append begin", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var locked string
	err = tx.QueryRow(ctx, `SELECT id FROM runs WHERE id = $1 FOR UPDATE`, id).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Step{}, ErrNotFound
	}
	if err != nil {
		return Step{}, dbErr("append lock", err)
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(seq), 0) + 1 FROM steps WHERE run_id = $1`, id).Scan(&st.Seq); err != nil {
		return Step{}, dbErr("append seq", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO steps (run_id, seq, kind, name, input, output, latency_ms, tokens_in, tokens_out, error)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		id, st.Seq, st.Kind, st.Name, nullIfEmptyJSON(st.Input), nullIfEmptyJSON(st.Output),
		st.LatencyMS, st.TokensIn, st.TokensOut, nullIfEmpty(st.Error))
	if err != nil {
		return Step{}, dbErr("append insert", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Step{}, dbErr("append commit", err)
	}
	s.fan.publish(id, st)
	return st, nil
}

func (s *PGStore) Finish(id, status, evalResult string) (Run, error) {
	if err := validateFinish(status); err != nil {
		return Run{}, err
	}
	if !uuidShape.MatchString(id) {
		return Run{}, ErrNotFound
	}
	ctx, cancel := callCtx()
	defer cancel()
	endedAt := time.Now().UTC().Truncate(time.Microsecond)
	r, err := scanRun(s.pool.QueryRow(ctx, `UPDATE runs SET status = $2, ended_at = $3, eval_result = $4
		WHERE id = $1 AND status = 'running' RETURNING id, task, source, model, status, COALESCE(repo, ''), COALESCE(branch, ''), started_at, ended_at, COALESCE(eval_result, '')`, id, status, endedAt, nullIfEmpty(evalResult)))
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs WHERE id = $1)`, id).Scan(&exists); err != nil {
			return Run{}, dbErr("finish exists", err)
		}
		if !exists {
			return Run{}, ErrNotFound
		}
		return Run{}, ErrAlreadyFinished
	}
	if err != nil {
		return Run{}, dbErr("finish", err)
	}
	if r.Steps, err = s.steps(ctx, id); err != nil {
		return Run{}, dbErr("finish steps", err)
	}
	return r, nil
}

func (s *PGStore) Subscribe(id string) (<-chan Step, func()) {
	return s.fan.subscribe(id)
}
