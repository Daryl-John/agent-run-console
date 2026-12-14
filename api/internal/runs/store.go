// Package runs holds the run and step model and two Store implementations:
// MemStore (in memory) and PGStore (Postgres, see db/migrations). Both share
// input validation and in-process SSE fan-out.
package runs

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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
	fan  *fanout
}

// NewMemStore returns an empty in-memory store.
func NewMemStore() *MemStore {
	return &MemStore{runs: map[string]*Run{}, fan: newFanout()}
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (m *MemStore) Create(r Run) (Run, error) {
	r, err := validateCreate(r)
	if err != nil {
		return Run{}, err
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
	if err := validateStep(s); err != nil {
		return Step{}, err
	}
	m.mu.Lock()
	r, ok := m.runs[id]
	if !ok {
		m.mu.Unlock()
		return Step{}, ErrNotFound
	}
	s.Seq = len(r.Steps) + 1
	r.Steps = append(r.Steps, s)
	m.mu.Unlock()
	m.fan.publish(id, s)
	return s, nil
}

func (m *MemStore) Finish(id, status, evalResult string) (Run, error) {
	if err := validateFinish(status); err != nil {
		return Run{}, err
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
	return m.fan.subscribe(id)
}
