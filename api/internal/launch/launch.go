// Package launch starts runner processes for launched runs. It starts host
// processes from API input, so it is a security hot spot: every argument is a
// separate argv entry (never a shell), models come from a fixed allowlist, and
// the number of children is capped.
package launch

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

// ErrBusy is returned when there are not enough free process slots.
var ErrBusy = errors.New("too many runner processes")

// ErrInvalid is returned for a model that is not allowed.
var ErrInvalid = errors.New("invalid model")

var mockLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// killGrace is how long Shutdown waits after SIGTERM before sending SIGKILL.
const killGrace = 5 * time.Second

// Model is a validated model string split into the runner's flags.
type Model struct {
	Name     string // the string the caller sent, stored as the run's model
	Provider string // runner --provider
	Arg      string // runner --model
	Sandbox  string // claude-code and codex only: read-only or workspace-write
}

// NeedsToken reports whether launching m requires the launch token. Only mock
// and ollama are exempt; every other provider is denied by default.
func (m Model) NeedsToken() bool {
	return m.Provider != "mock" && m.Provider != "ollama"
}

// Launcher starts and tracks runner processes. Set the exported fields before use.
type Launcher struct {
	Python       string   // interpreter, default python3
	Script       string   // runner script, default ../runner/runner.py
	BaseURL      string   // passed to children as CONSOLE_API
	OllamaModels []string // names allowed after "ollama:"
	// OpenRouterModels are the ids allowed after "openrouter:". They are only
	// accepted while OpenRouterKeySet is true. The key itself is never stored.
	OpenRouterModels []string
	OpenRouterKeySet bool
	LaunchToken      string // required X-Launch-Token value; never logged or returned
	// LaunchTokenConfigured is false when LaunchToken was generated, so
	// only models that do not need a token may be launched without it.
	LaunchTokenConfigured bool
	MaxPerLaunch          int
	MaxConcurrent         int
	// ClaudeCode enables the claude-code model. Off by default.
	ClaudeCode    bool
	Claude        string        // claude executable, default claude
	ClaudeTimeout time.Duration // per claude-code run, default 10 minutes
	CodexEnabled  bool          // allow the codex model (CONSOLE_ENABLE_CODEX=1)
	CodexBin      string        // codex executable, default codex
	CodexTimeout  time.Duration // wall-clock limit for one codex run

	store runs.Store

	mu       sync.Mutex
	reserved int
	closed   bool
	children map[string]*child // by run id
	wg       sync.WaitGroup
}

type child struct {
	cmd   *exec.Cmd
	done  chan struct{}
	group bool // signal the whole process group (claude-code)
}

// New returns a Launcher with the default paths and caps. It finishes runs in store.
func New(store runs.Store) *Launcher {
	return &Launcher{
		Python:        "python3",
		Script:        "../runner/runner.py",
		Claude:        "claude",
		ClaudeTimeout: 10 * time.Minute,
		MaxPerLaunch:  4,
		MaxConcurrent: 8,
		CodexBin:      "codex",
		CodexTimeout:  10 * time.Minute,
		store:         store,
		children:      map[string]*child{},
	}
}

// ModelInfo describes one listable model. It carries only what the UI may
// show: no keys, tokens, paths or env values.
type ModelInfo struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Enabled  bool   `json:"enabled"`
	Reason   string `json:"reason,omitempty"`
}

// Models lists every model a client can pick, in a fixed order. Enabled is true
// exactly when a launch of that single model would be accepted: ParseModels
// accepts it and (!NeedsToken() or a launch token is configured). A model that
// is otherwise enabled but token-gated gets a Reason when no token is
// configured. mock:<label> is not listed.
func (l *Launcher) Models() []ModelInfo {
	out := []ModelInfo{{Name: "mock", Provider: "mock", Enabled: true}}
	for _, m := range l.OllamaModels {
		out = append(out, ModelInfo{Name: "ollama:" + m, Provider: "ollama", Enabled: true})
	}
	for _, m := range l.OpenRouterModels {
		out = append(out, l.gate(ModelInfo{Name: "openrouter:" + m, Provider: "openrouter", Enabled: l.OpenRouterKeySet}))
	}
	return append(out,
		l.gate(ModelInfo{Name: "claude-code", Provider: "claude-code", Enabled: l.ClaudeCode}),
		l.gate(ModelInfo{Name: "codex", Provider: "codex", Enabled: l.CodexEnabled}),
	)
}

// gate disables an otherwise enabled token-gated entry while no launch token is configured.
func (l *Launcher) gate(e ModelInfo) ModelInfo {
	if e.Enabled && (Model{Provider: e.Provider}).NeedsToken() && !l.LaunchTokenConfigured {
		e.Enabled = false
		e.Reason = "needs CONSOLE_LAUNCH_TOKEN"
	}
	return e
}

// ParseModels validates a launch's model list. It accepts mock, mock:<label>
// and ollama:<name> for the configured names, plus codex when enabled; it rejects an empty list,
// duplicates and a list over MaxPerLaunch.
func (l *Launcher) ParseModels(models []string) ([]Model, error) {
	if len(models) == 0 {
		return nil, fmt.Errorf("%w: models must not be empty", ErrInvalid)
	}
	if len(models) > l.MaxPerLaunch {
		return nil, fmt.Errorf("%w: at most %d models per launch", ErrInvalid, l.MaxPerLaunch)
	}
	seen := map[string]bool{}
	out := make([]Model, 0, len(models))
	for _, s := range models {
		if seen[s] {
			return nil, fmt.Errorf("%w: duplicate model %q", ErrInvalid, s)
		}
		seen[s] = true
		m, ok := l.parseModel(s)
		if !ok {
			return nil, fmt.Errorf("%w: model %q is not allowed", ErrInvalid, s)
		}
		out = append(out, m)
	}
	return out, nil
}

func (l *Launcher) parseModel(s string) (Model, bool) {
	if s == "claude-code" && l.ClaudeCode {
		return Model{Name: s, Provider: "claude-code", Arg: s}, true
	}
	if s == "mock" {
		return Model{Name: s, Provider: "mock", Arg: s}, true
	}
	if label, ok := strings.CutPrefix(s, "mock:"); ok && mockLabel.MatchString(label) {
		return Model{Name: s, Provider: "mock", Arg: s}, true
	}
	if s == "codex" && l.CodexEnabled {
		return Model{Name: s, Provider: "codex", Arg: s}, true
	}
	if name, ok := strings.CutPrefix(s, "ollama:"); ok {
		for _, allowed := range l.OllamaModels {
			if name == allowed {
				return Model{Name: s, Provider: "ollama", Arg: name}, true
			}
		}
	}
	if name, ok := strings.CutPrefix(s, "openrouter:"); ok && l.OpenRouterKeySet {
		for _, allowed := range l.OpenRouterModels {
			if name == allowed {
				return Model{Name: s, Provider: "openrouter", Arg: name}, true
			}
		}
	}
	return Model{}, false
}

// Reserve takes n process slots at once, or returns ErrBusy and takes none.
func (l *Launcher) Reserve(n int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if free := l.MaxConcurrent - l.reserved; n > free {
		return fmt.Errorf("%w: %d free, %d needed", ErrBusy, max(free, 0), n)
	}
	l.reserved += n
	return nil
}

// Release returns n reserved slots that were never started.
func (l *Launcher) Release(n int) {
	l.mu.Lock()
	l.reserved -= n
	l.mu.Unlock()
}

// Start runs the runner for an existing run using one reserved slot. The slot
// is released when the child exits or fails to start. A run still running at
// that point is finished as failed.
func (l *Launcher) Start(runID string, m Model, task string) {
	switch m.Provider {
	case "claude-code":
		l.startClaude(runID, task, m.Sandbox)
		return
	case "codex":
		l.startCodex(runID, m, task)
		return
	}
	cmd := exec.Command(l.Python, l.Script,
		"--run-id="+runID, "--provider="+m.Provider, "--model="+m.Arg, "--task="+task)
	cmd.Env = append(childEnv(os.Environ()), "CONSOLE_API="+l.BaseURL)
	// Stdout and stderr stay nil: the child writes to /dev/null.
	// Own process group, so a Ctrl-C at the terminal reaches only the API,
	// which then stops the children in Shutdown.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		l.end(runID)
		return
	}
	if err := cmd.Start(); err != nil {
		l.mu.Unlock()
		l.end(runID)
		return
	}
	c := &child{cmd: cmd, done: make(chan struct{})}
	l.children[runID] = c
	l.wg.Add(1)
	l.mu.Unlock()

	go func() {
		defer l.wg.Done()
		_ = cmd.Wait()
		l.mu.Lock()
		delete(l.children, runID)
		l.mu.Unlock()
		l.end(runID)
		close(c.done)
	}()
}

// end finishes the run as failed unless it already finished, then frees a slot.
func (l *Launcher) end(runID string) {
	if _, err := l.store.Finish(runID, "failed", "fail"); err != nil && !errors.Is(err, runs.ErrAlreadyFinished) {
		log.Printf("launch: finish run %s: %v", runID, err)
	}
	l.Release(1)
}

// Shutdown stops every tracked child: SIGTERM, then SIGKILL after 5 s. It
// returns once no child is tracked or ctx is done. New starts are refused.
func (l *Launcher) Shutdown(ctx context.Context) {
	l.mu.Lock()
	l.closed = true
	live := make([]*child, 0, len(l.children))
	for _, c := range l.children {
		live = append(live, c)
	}
	l.mu.Unlock()

	signalAll(live, syscall.SIGTERM)
	timer := time.NewTimer(killGrace)
	defer timer.Stop()
	select {
	case <-l.waitAll():
		return
	case <-timer.C:
	case <-ctx.Done():
	}
	signalAll(live, syscall.SIGKILL)
	select {
	case <-l.waitAll():
	case <-ctx.Done():
	}
}

// Pids returns the pids of the tracked children.
func (l *Launcher) Pids() []int {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]int, 0, len(l.children))
	for _, c := range l.children {
		out = append(out, c.cmd.Process.Pid)
	}
	return out
}

func (l *Launcher) waitAll() <-chan struct{} {
	ch := make(chan struct{})
	go func() { l.wg.Wait(); close(ch) }()
	return ch
}

func signalAll(cs []*child, sig syscall.Signal) {
	for _, c := range cs {
		select {
		case <-c.done:
		default:
			if c.group {
				_ = syscall.Kill(-c.cmd.Process.Pid, sig)
			} else {
				_ = c.cmd.Process.Signal(sig)
			}
		}
	}
}

// childEnv drops CONSOLE_LAUNCH_TOKEN so runners never see the launch token.
func childEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		if !strings.HasPrefix(e, "CONSOLE_LAUNCH_TOKEN=") {
			out = append(out, e)
		}
	}
	return out
}
