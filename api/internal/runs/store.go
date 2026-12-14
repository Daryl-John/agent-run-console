// Package runs holds the run and step model and an in-memory store.
// A Postgres store with the same interface comes next (see db/migrations).
package runs

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrNotFound is returned when a run does not exist.
var ErrNotFound = errors.New("run not found")

// ErrInvalid is wrapped by every validation error.
var ErrInvalid = errors.New("invalid input")

// ErrAlreadyFinished is returned when a run that is no longer running is finished again.
var ErrAlreadyFinished = errors.New("run already finished")

// Run is one agent session: a task worked by one model from one source.
type Run struct {
	ID         string     `json:"id"`
	Task       string     `json:"task"`
	Source     string     `json:"source"`
	Model      string     `json:"model"`
	Status     string     `json:"status"`
	Repo       string     `json:"repo,omitempty"`
	Branch     string     `json:"branch,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	EvalResult string     `json:"eval_result,omitempty"`
	Steps      []Step     `json:"steps,omitempty"`
}

// Step is one model call or tool call inside a run.
type Step struct {
	Seq       int             `json:"seq"`
	Kind      string          `json:"kind"` // "model" or "tool"
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input,omitempty"`
	Output    json.RawMessage `json:"output,omitempty"`
	LatencyMS int             `json:"latency_ms"`
	TokensIn  int             `json:"tokens_in"`
	TokensOut int             `json:"tokens_out"`
	Error     string          `json:"error,omitempty"`
}

// Store keeps runs and fans out new steps to subscribers.
type Store interface {
	Create(r Run) (Run, error)
	Get(id string) (Run, error)
	List(source string) ([]Run, error)
	AppendStep(id string, s Step) (Step, error)
	Finish(id, status, evalResult string) (Run, error)
	Subscribe(id string) (<-chan Step, func())
}

// MemStore is a thread-safe in-memory Store.
type MemStore struct {
	mu   sync.Mutex
	runs map[string]*Run
	subs map[string]map[chan Step]struct{}
}

// NewMemStore returns an empty in-memory store.
func NewMemStore() *MemStore {
	return &MemStore{runs: map[string]*Run{}, subs: map[string]map[chan Step]struct{}{}}
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (m *MemStore) Create(r Run) (Run, error) {
	if r.Task == "" || r.Model == "" {
		return Run{}, fmt.Errorf("%w: task and model are required", ErrInvalid)
	}
	if r.Source == "" {
		r.Source = "console"
	}
	switch r.Source {
	case "console", "claude_code", "codex":
	default:
		return Run{}, fmt.Errorf("%w: source must be one of console, claude_code, codex", ErrInvalid)
	}
	r.ID = newID()
	r.Status = "running"
	r.StartedAt = time.Now().UTC()
	r.Steps = nil
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[r.ID] = &r
	return r, nil
}

func (m *MemStore) Get(id string) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, ErrNotFound
	}
	out := *r
	out.Steps = append([]Step(nil), r.Steps...)
	return out, nil
}

func (m *MemStore) List(source string) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Run, 0, len(m.runs))
	for _, r := range m.runs {
		if source != "" && r.Source != source {
			continue
		}
		c := *r
		c.Steps = nil
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out, nil
}

func (m *MemStore) AppendStep(id string, s Step) (Step, error) {
	if s.Kind != "model" && s.Kind != "tool" {
		return Step{}, fmt.Errorf(`%w: kind must be "model" or "tool"`, ErrInvalid)
	}
	if strings.TrimSpace(s.Name) == "" {
		return Step{}, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if s.LatencyMS < 0 {
		return Step{}, fmt.Errorf("%w: latency_ms must be >= 0", ErrInvalid)
	}
	m.mu.Lock()
	r, ok := m.runs[id]
	if !ok {
		m.mu.Unlock()
		return Step{}, ErrNotFound
	}
	s.Seq = len(r.Steps) + 1
	r.Steps = append(r.Steps, s)
	subs := make([]chan Step, 0, len(m.subs[id]))
	for ch := range m.subs[id] {
		subs = append(subs, ch)
	}
	m.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- s:
		default: // slow subscriber: drop rather than block ingest
			log.Printf("dropped step for slow subscriber: run %s seq %d", id, s.Seq)
		}
	}
	return s, nil
}

func (m *MemStore) Finish(id, status, evalResult string) (Run, error) {
	if status != "passed" && status != "failed" && status != "done" {
		return Run{}, fmt.Errorf("%w: status must be one of passed, failed, done", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, ErrNotFound
	}
	if r.Status != "running" {
		return Run{}, ErrAlreadyFinished
	}
	now := time.Now().UTC()
	r.Status, r.EvalResult, r.EndedAt = status, evalResult, &now
	return *r, nil
}

func (m *MemStore) Subscribe(id string) (<-chan Step, func()) {
	ch := make(chan Step, 64)
	m.mu.Lock()
	if m.subs[id] == nil {
		m.subs[id] = map[chan Step]struct{}{}
	}
	m.subs[id][ch] = struct{}{}
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		delete(m.subs[id], ch)
		if len(m.subs[id]) == 0 {
			delete(m.subs, id)
		}
		m.mu.Unlock()
	}
}
