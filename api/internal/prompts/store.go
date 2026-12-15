// Package prompts holds saved prompts and their batches: the PromptStore
// interface with an in-memory and a Postgres implementation. The Postgres
// tables are in db/migrations/.
package prompts

import (
	"crypto/rand"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ErrNotFound is returned when a prompt does not exist.
var ErrNotFound = errors.New("prompt not found")

// ErrInvalid is wrapped by every validation error.
var ErrInvalid = errors.New("invalid input")

// Prompt is a saved task that can be run against several models.
type Prompt struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Task      string    `json:"task"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Batch is one launch of a prompt. RunIDs are the runs it started, in launch
// order; the link is stored on the batch (in memory for MemStore, in
// batches.run_ids on Postgres), not on the run.
type Batch struct {
	ID        string    `json:"id"`
	PromptID  string    `json:"prompt_id"`
	RunIDs    []string  `json:"run_ids"`
	CreatedAt time.Time `json:"created_at"`
}

// PromptStore keeps prompts and their batches. An unknown or malformed id is ErrNotFound.
type PromptStore interface {
	Create(p Prompt) (Prompt, error)
	Get(id string) (Prompt, error)
	List() ([]Prompt, error)
	Update(id string, p Prompt) (Prompt, error)
	Delete(id string) error
	CreateBatch(promptID string, runIDs []string) (Batch, error)
	ListBatches(promptID string) ([]Batch, error)
}

// MemStore is an in-memory PromptStore, safe for concurrent use.
type MemStore struct {
	mu      sync.Mutex
	prompts map[string]Prompt
	batches map[string][]Batch // by prompt id, oldest first
}

func NewMemStore() *MemStore {
	return &MemStore{prompts: map[string]Prompt{}, batches: map[string][]Batch{}}
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (m *MemStore) Create(p Prompt) (Prompt, error) {
	p, err := validate(p)
	if err != nil {
		return Prompt{}, err
	}
	now := time.Now().UTC()
	p.ID, p.CreatedAt, p.UpdatedAt = newID(), now, now
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prompts[p.ID] = p
	return p, nil
}

func (m *MemStore) Get(id string) (Prompt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.prompts[id]
	if !ok {
		return Prompt{}, ErrNotFound
	}
	return p, nil
}

func (m *MemStore) List() ([]Prompt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Prompt, 0, len(m.prompts))
	for _, p := range m.prompts {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *MemStore) Update(id string, p Prompt) (Prompt, error) {
	p, err := validate(p)
	if err != nil {
		return Prompt{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.prompts[id]
	if !ok {
		return Prompt{}, ErrNotFound
	}
	cur.Name, cur.Task, cur.UpdatedAt = p.Name, p.Task, time.Now().UTC()
	m.prompts[id] = cur
	return cur, nil
}

func (m *MemStore) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.prompts[id]; !ok {
		return ErrNotFound
	}
	delete(m.prompts, id)
	delete(m.batches, id)
	return nil
}

func (m *MemStore) CreateBatch(promptID string, runIDs []string) (Batch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.prompts[promptID]; !ok {
		return Batch{}, ErrNotFound
	}
	b := Batch{ID: newID(), PromptID: promptID, RunIDs: append([]string{}, runIDs...), CreatedAt: time.Now().UTC()}
	m.batches[promptID] = append(m.batches[promptID], b)
	return b, nil
}

func (m *MemStore) ListBatches(promptID string) ([]Batch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.prompts[promptID]; !ok {
		return nil, ErrNotFound
	}
	src := m.batches[promptID]
	out := make([]Batch, len(src))
	for i, b := range src {
		out[len(src)-1-i] = b // newest first
	}
	return out, nil
}
