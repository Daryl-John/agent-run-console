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
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

const (
	maxCodexLine   = 1 << 20 // longest JSONL line that is parsed
	maxCodexOutput = 8192    // characters of command output kept per step
	codexWaitDelay = 2 * time.Second
)

// codexArgs is the whole codex argv. The task comes after "--" so it is never
// read as a flag or subcommand. No approval or sandbox bypass flag is ever added.
func codexArgs(bin, sandbox, dir, task string) []string {
	return []string{bin, "exec", "--json", "--ephemeral", "--skip-git-repo-check",
		"--sandbox", sandbox, "-C", dir, "--", task}
}

// codexEnv is childEnv without the OpenAI API-key variables, so codex uses the
// machine's ChatGPT login, and without OPENROUTER_API_KEY, which it never uses.
func codexEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range childEnv(env) {
		if !strings.HasPrefix(e, "OPENAI_API_KEY=") &&
			!strings.HasPrefix(e, "CODEX_ACCESS_TOKEN=") &&
			!strings.HasPrefix(e, "CODEX_API_KEY=") &&
			!strings.HasPrefix(e, "OPENROUTER_API_KEY=") {
			out = append(out, e)
		}
	}
	return out
}

// startCodex runs codex exec in a fresh scratch dir, turns its JSONL output
// into steps, and finishes the run. It uses one reserved slot.
func (l *Launcher) startCodex(runID string, m Model, task string) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		l.end(runID)
		return
	}
	dir, err := os.MkdirTemp("", "console-codex-")
	if err != nil {
		l.mu.Unlock()
		l.failCodex(runID, "create scratch dir failed", -1, false)
		l.end(runID)
		return
	}
	args := codexArgs(l.CodexBin, m.Sandbox, dir, task)
	pr, pw := io.Pipe()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = codexEnv(os.Environ())
	// Stdin and stderr stay nil: EOF in, /dev/null out.
	cmd.Stdout = pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = codexWaitDelay
	if err := cmd.Start(); err != nil {
		l.mu.Unlock()
		_ = os.RemoveAll(dir)
		l.failCodex(runID, "start codex failed", -1, false)
		l.end(runID)
		return
	}
	c := &child{cmd: cmd, done: make(chan struct{}), group: true}
	l.children[runID] = c
	l.wg.Add(1)
	l.mu.Unlock()

	var timedOut atomic.Bool
	pgid := cmd.Process.Pid
	timer := time.AfterFunc(l.CodexTimeout, func() {
		timedOut.Store(true)
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		time.AfterFunc(killGrace, func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })
	})

	go func() {
		defer l.wg.Done()
		res := make(chan codexResult, 1)
		go func() { res <- l.readCodex(runID, pr) }()
		waitErr := cmd.Wait()
		timer.Stop()
		if timedOut.Load() {
			_ = syscall.Kill(-pgid, syscall.SIGKILL) // stragglers
		}
		_ = pw.Close()
		r := <-res
		_ = os.RemoveAll(dir)

		l.mu.Lock()
		delete(l.children, runID)
		closed := l.closed
		l.mu.Unlock()

		code := cmd.ProcessState.ExitCode()
		var reason string
		switch {
		case timedOut.Load():
			reason = fmt.Sprintf("timed out after %s", l.CodexTimeout)
		case closed && code != 0:
			reason = "stopped at API shutdown"
		case code != 0:
			reason = fmt.Sprintf("exit code %d", code)
		case r.failure != "":
			reason = r.failure
		case waitErr != nil && !errors.Is(waitErr, exec.ErrWaitDelay):
			reason = "wait failed"
		}
		if reason == "" {
			if _, err := l.store.Finish(runID, "done", ""); err != nil {
				log.Printf("launch: finish run %s: %v", runID, err)
			}
		} else {
			if r.failure != "" && r.failure != reason {
				reason += ": " + r.failure
			}
			l.failCodex(runID, reason, code, timedOut.Load())
		}
		l.end(runID)
		close(c.done)
	}()
}

// failCodex appends the closing codex_exit step and finishes the run as failed.
func (l *Launcher) failCodex(runID, reason string, code int, timedOut bool) {
	out, _ := json.Marshal(map[string]any{"exit_code": code, "timed_out": timedOut})
	l.appendStep(runID, runs.Step{Kind: "tool", Name: "codex_exit", Output: out, Error: reason})
	if _, err := l.store.Finish(runID, "failed", "fail"); err != nil && !errors.Is(err, runs.ErrAlreadyFinished) {
		log.Printf("launch: finish run %s: %v", runID, err)
	}
}

func (l *Launcher) appendStep(runID string, s runs.Step) {
	if _, err := l.store.AppendStep(runID, s); err != nil {
		log.Printf("launch: append step to run %s: %v", runID, err)
	}
}

type codexResult struct {
	failure string // message from a turn.failed or error event
}

type codexEvent struct {
	Type  string     `json:"type"`
	Item  *codexItem `json:"item"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error   struct{ Message string } `json:"error"`
	Message string                   `json:"message"`
}

type codexItem struct {
	ID               string `json:"id"`
	Type             string `json:"type"`
	Command          string `json:"command"`
	AggregatedOutput string `json:"aggregated_output"`
	ExitCode         *int   `json:"exit_code"`
	Status           string `json:"status"`
	Text             string `json:"text"`
}

// readCodex parses codex's JSONL stdout until EOF and appends steps as events arrive.
func (l *Launcher) readCodex(runID string, r io.Reader) codexResult {
	var res codexResult
	br := bufio.NewReaderSize(r, 64*1024)
	started := map[string]time.Time{}
	prev := time.Now()
	turnStart := prev
	for {
		line, ok := readLine(br)
		if line == nil && !ok {
			return res
		}
		now := time.Now()
		var ev codexEvent
		if line != nil && json.Unmarshal(line, &ev) == nil {
			l.handleCodexEvent(runID, ev, now, prev, &turnStart, started, &res)
			prev = now
		}
		if !ok {
			return res
		}
	}
}

// readLine returns the next line, or nil for one over maxCodexLine. ok is false at EOF.
func readLine(br *bufio.Reader) (line []byte, ok bool) {
	var buf []byte
	tooLong := false
	for {
		part, isPrefix, err := br.ReadLine()
		if err != nil {
			if len(buf) > 0 && !tooLong {
				return buf, false
			}
			return nil, false
		}
		if !tooLong {
			buf = append(buf, part...)
			if len(buf) > maxCodexLine {
				tooLong, buf = true, nil
			}
		}
		if !isPrefix {
			if tooLong {
				return nil, true
			}
			return buf, true
		}
	}
}

func (l *Launcher) handleCodexEvent(runID string, ev codexEvent, now, prev time.Time, turnStart *time.Time, started map[string]time.Time, res *codexResult) {
	switch ev.Type {
	case "turn.started":
		*turnStart = now
	case "item.started":
		if ev.Item != nil && ev.Item.Type == "command_execution" {
			started[ev.Item.ID] = now
		}
	case "item.completed":
		if ev.Item == nil {
			return
		}
		it := ev.Item
		switch it.Type {
		case "command_execution":
			in, _ := json.Marshal(map[string]any{"command": it.Command})
			out, _ := json.Marshal(map[string]any{
				"status": it.Status, "exit_code": it.ExitCode, "output": truncate(it.AggregatedOutput, maxCodexOutput)})
			s := runs.Step{Kind: "tool", Name: "command_execution", Input: in, Output: out}
			if t, ok := started[it.ID]; ok {
				s.LatencyMS = int(now.Sub(t).Milliseconds())
			}
			if it.ExitCode != nil && *it.ExitCode != 0 {
				s.Error = fmt.Sprintf("exit code %d", *it.ExitCode)
			} else if it.Status != "completed" {
				s.Error = "status " + it.Status
			}
			l.appendStep(runID, s)
		case "agent_message":
			out, _ := json.Marshal(map[string]any{"text": it.Text})
			l.appendStep(runID, runs.Step{Kind: "model", Name: "agent_message", Output: out,
				LatencyMS: int(now.Sub(prev).Milliseconds())})
		}
	case "turn.completed":
		l.appendStep(runID, runs.Step{Kind: "model", Name: "turn_usage",
			LatencyMS: int(now.Sub(*turnStart).Milliseconds()),
			TokensIn:  ev.Usage.InputTokens, TokensOut: ev.Usage.OutputTokens})
	case "turn.failed", "error":
		msg := ev.Error.Message
		if msg == "" {
			msg = ev.Message
		}
		if msg == "" {
			msg = ev.Type
		}
		if res.failure == "" {
			res.failure = truncate(msg, 500)
		}
	}
}

func truncate(s string, n int) string {
	if rs := []rune(s); len(rs) > n {
		return string(rs[:n])
	}
	return s
}
