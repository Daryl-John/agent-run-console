package launch

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

// Sandbox modes for a claude-code run.
const (
	SandboxReadOnly       = "read-only"
	SandboxWorkspaceWrite = "workspace-write"
)

// maxStreamLine is the longest stream-json line the launcher parses.
const maxStreamLine = 10 << 20

// ParseSandbox validates a launch's sandbox field. Empty means read-only.
func ParseSandbox(s string) (string, error) {
	switch s {
	case "", SandboxReadOnly:
		return SandboxReadOnly, nil
	case SandboxWorkspaceWrite:
		return s, nil
	}
	return "", fmt.Errorf("%w: sandbox must be %q or %q", ErrInvalid, SandboxReadOnly, SandboxWorkspaceWrite)
}

// claudeArgs builds the claude argv. The task is the last entry, after "--",
// because --tools and --allowedTools are variadic. It never contains a
// permission-skipping flag or the Bash tool.
func claudeArgs(task, sandbox, settingsPath string) []string {
	args := []string{
		"-p", "--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--settings", settingsPath, "--restricted", "--strict-mcp-config", "--permission-prompts", "none",
	}
	if sandbox == SandboxWorkspaceWrite {
		args = append(args, "--permission-mode", "acceptEdits",
			"--tools", "Read,Glob,Grep,Edit,Write", "--allowedTools", "Read,Glob,Grep,Edit,Write")
	} else {
		args = append(args, "--permission-mode", "dontAsk",
			"--tools", "Read,Glob,Grep", "--allowedTools", "Read,Glob,Grep")
	}
	return append(args, "--", task)
}

// claudeEnv is childEnv without ANTHROPIC_API_KEY, so the CLI uses the
// machine's login, and without OPENROUTER_API_KEY, which it never uses.
func claudeEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range childEnv(env) {
		if !strings.HasPrefix(e, "ANTHROPIC_API_KEY=") &&
			!strings.HasPrefix(e, "OPENROUTER_API_KEY=") {
			out = append(out, e)
		}
	}
	return out
}

// startClaude runs the claude CLI for an existing run using one reserved slot.
func (l *Launcher) startClaude(runID, task, sandbox string) {
	started := time.Now()
	dir, err := os.MkdirTemp("", "console-claude-")
	if err != nil {
		l.endClaude(runID, "failed to start", false)
		return
	}
	settings := filepath.Join(dir, "settings.json")
	work := filepath.Join(dir, "work")
	if err := os.WriteFile(settings, []byte(`{"disableAllHooks":true}`), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		l.endClaude(runID, "failed to start", false)
		return
	}
	if err := os.Mkdir(work, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		l.endClaude(runID, "failed to start", false)
		return
	}
	cmd := exec.Command(l.Claude, claudeArgs(task, sandbox, settings)...)
	cmd.Dir = work
	cmd.Env = claudeEnv(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(dir)
		l.endClaude(runID, "failed to start", false)
		return
	}

	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		_ = os.RemoveAll(dir)
		l.endClaude(runID, "failed to start", false)
		return
	}
	if err := cmd.Start(); err != nil {
		l.mu.Unlock()
		_ = os.RemoveAll(dir)
		l.endClaude(runID, "failed to start", false)
		return
	}
	c := &child{cmd: cmd, done: make(chan struct{}), group: true}
	l.children[runID] = c
	l.wg.Add(1)
	l.mu.Unlock()

	go func() {
		defer l.wg.Done()
		var timedOut atomic.Bool
		timeout := l.ClaudeTimeout
		timer := time.AfterFunc(timeout, func() {
			timedOut.Store(true)
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		})
		p := newStreamParser(l.store, runID, started)
		sc := bufio.NewScanner(pipe)
		sc.Buffer(make([]byte, 0, 64*1024), maxStreamLine)
		for sc.Scan() {
			p.Line(sc.Bytes(), time.Now())
		}
		// Read to EOF so a full pipe never blocks claude.
		_, _ = io.Copy(io.Discard, pipe)
		waitErr := cmd.Wait()
		timer.Stop()
		p.Close()
		_ = os.RemoveAll(dir)

		reason := ""
		switch {
		case timedOut.Load():
			reason = "timeout after " + timeout.String()
		case waitErr != nil:
			reason = fmt.Sprintf("claude exited with status %d", cmd.ProcessState.ExitCode())
		case !p.gotResult:
			reason = "no result event"
		}
		l.mu.Lock()
		delete(l.children, runID)
		l.mu.Unlock()
		l.endClaude(runID, reason, reason == "" && p.success)
		close(c.done)
	}()
}

// endClaude finishes a claude-code run, then frees its slot. A non-empty
// reason is recorded as a claude_exit step; ok ends the run done, else failed.
func (l *Launcher) endClaude(runID, reason string, ok bool) {
	if reason != "" {
		if _, err := l.store.AppendStep(runID, runs.Step{Kind: "tool", Name: "claude_exit", Error: reason}); err != nil {
			log.Printf("launch: append step %s: %v", runID, err)
		}
	}
	status, eval := "failed", "fail"
	if ok {
		status, eval = "done", ""
	}
	if _, err := l.store.Finish(runID, status, eval); err != nil && !errors.Is(err, runs.ErrAlreadyFinished) {
		log.Printf("launch: finish run %s: %v", runID, err)
	}
	l.Release(1)
}

type pendingCall struct {
	name    string
	input   json.RawMessage
	arrival time.Time
}

// streamParser turns claude's stream-json lines into run steps.
type streamParser struct {
	store     runs.Store
	runID     string
	start     time.Time
	last      time.Time
	pending   map[string]pendingCall
	order     []string
	gotResult bool
	success   bool
}

func newStreamParser(store runs.Store, runID string, start time.Time) *streamParser {
	return &streamParser{store: store, runID: runID, start: start, last: start, pending: map[string]pendingCall{}}
}

func (p *streamParser) append(s runs.Step) {
	if _, err := p.store.AppendStep(p.runID, s); err != nil {
		log.Printf("launch: append step %s: %v", p.runID, err)
	}
}

func ms(d time.Duration) int { return int(d / time.Millisecond) }

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

type streamEvent struct {
	Type    string `json:"type"`
	Message struct {
		Content []struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
			Content   json.RawMessage `json:"content"`
			IsError   bool            `json:"is_error"`
		} `json:"content"`
	} `json:"message"`
	Subtype      string          `json:"subtype"`
	IsError      bool            `json:"is_error"`
	Result       json.RawMessage `json:"result"`
	TotalCostUSD json.RawMessage `json:"total_cost_usd"`
	NumTurns     json.RawMessage `json:"num_turns"`
	DurationMS   json.RawMessage `json:"duration_ms"`
	Usage        struct {
		In            int `json:"input_tokens"`
		CacheCreation int `json:"cache_creation_input_tokens"`
		CacheRead     int `json:"cache_read_input_tokens"`
		Out           int `json:"output_tokens"`
	} `json:"usage"`
}

// Line handles one stdout line read at the given time. Lines that are not
// JSON, and events of other types, are ignored.
func (p *streamParser) Line(line []byte, at time.Time) {
	var ev streamEvent
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	switch ev.Type {
	case "assistant":
		for _, b := range ev.Message.Content {
			switch b.Type {
			case "text":
				p.append(runs.Step{Kind: "model", Name: "assistant", Output: mustJSON(map[string]string{"text": b.Text}), LatencyMS: ms(at.Sub(p.last))})
				p.last = at
			case "tool_use":
				p.pending[b.ID] = pendingCall{name: b.Name, input: b.Input, arrival: at}
				p.order = append(p.order, b.ID)
			}
		}
	case "user":
		for _, b := range ev.Message.Content {
			call, ok := p.pending[b.ToolUseID]
			if b.Type != "tool_result" || !ok {
				continue
			}
			delete(p.pending, b.ToolUseID)
			s := runs.Step{Kind: "tool", Name: call.name, Input: call.input,
				Output: mustJSON(map[string]json.RawMessage{"content": rawOrNull(b.Content)}), LatencyMS: ms(at.Sub(call.arrival))}
			if b.IsError {
				s.Error = "tool error"
				var text string
				if json.Unmarshal(b.Content, &text) == nil && text != "" {
					s.Error = text
				}
			}
			p.append(s)
			p.last = at
		}
	case "result":
		p.gotResult = true
		p.success = !ev.IsError && ev.Subtype == "success"
		p.append(runs.Step{Kind: "model", Name: "result",
			Output: mustJSON(map[string]json.RawMessage{
				"total_cost_usd": rawOrNull(ev.TotalCostUSD), "num_turns": rawOrNull(ev.NumTurns),
				"duration_ms": rawOrNull(ev.DurationMS), "subtype": mustJSON(ev.Subtype),
				"is_error": mustJSON(ev.IsError), "result": rawOrNull(ev.Result)}),
			LatencyMS: ms(at.Sub(p.start)),
			TokensIn:  ev.Usage.In + ev.Usage.CacheCreation + ev.Usage.CacheRead,
			TokensOut: ev.Usage.Out})
		p.last = at
	}
}

func rawOrNull(r json.RawMessage) json.RawMessage {
	if len(r) == 0 {
		return json.RawMessage("null")
	}
	return r
}

// Close records every tool call that never got a result.
func (p *streamParser) Close() {
	for _, id := range p.order {
		if call, ok := p.pending[id]; ok {
			p.append(runs.Step{Kind: "tool", Name: call.name, Input: call.input, Error: "no tool result"})
		}
	}
	p.pending = map[string]pendingCall{}
}
