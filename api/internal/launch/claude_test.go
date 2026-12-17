package launch

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func TestClaudeArgs(t *testing.T) {
	head := []string{"-p", "--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--settings", "/s/settings.json", "--restricted", "--strict-mcp-config", "--permission-prompts", "none"}
	task := "--dangerously-skip-permissions; rm -rf ~"
	cases := map[string][]string{
		SandboxReadOnly: {"--permission-mode", "dontAsk", "--tools", "Read,Glob,Grep", "--allowedTools", "Read,Glob,Grep"},
		SandboxWorkspaceWrite: {"--permission-mode", "acceptEdits",
			"--tools", "Read,Glob,Grep,Edit,Write", "--allowedTools", "Read,Glob,Grep,Edit,Write"},
	}
	for sandbox, flags := range cases {
		got := claudeArgs(task, sandbox, "/s/settings.json")
		want := append(append(slices.Clone(head), flags...), "--", task)
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", sandbox, got, want)
		}
		for _, a := range got[:len(got)-1] {
			for _, bad := range []string{"--dangerously-skip-permissions", "--allow-dangerously-skip-permissions", "bypassPermissions", "Bash"} {
				if strings.Contains(a, bad) {
					t.Errorf("%s: argv contains %q", sandbox, bad)
				}
			}
		}
	}
}

func TestParseSandbox(t *testing.T) {
	for in, want := range map[string]string{"": "read-only", "read-only": "read-only", "workspace-write": "workspace-write"} {
		if got, err := ParseSandbox(in); err != nil || got != want {
			t.Errorf("ParseSandbox(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"full", "READ-ONLY", " read-only", "bypass"} {
		if _, err := ParseSandbox(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseSandbox(%q) err = %v, want ErrInvalid", in, err)
		}
	}
}

func TestParseModelClaudeCode(t *testing.T) {
	l := &Launcher{MaxPerLaunch: 4}
	if _, ok := l.parseModel("claude-code"); ok {
		t.Fatal("accepted with flag off")
	}
	l.ClaudeCode = true
	m, ok := l.parseModel("claude-code")
	if !ok || m.Provider != "claude-code" || !m.NeedsToken() {
		t.Fatalf("got %+v ok=%v", m, ok)
	}
	for _, s := range []string{"claude-code:opus", "Claude-Code", "claude-code "} {
		if _, ok := l.parseModel(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestClaudeEnv(t *testing.T) {
	got := claudeEnv([]string{"PATH=/bin", "CONSOLE_LAUNCH_TOKEN=x", "ANTHROPIC_API_KEY=y", "OPENROUTER_API_KEY=r", "HOME=/h", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"})
	if !slices.Equal(got, []string{"PATH=/bin", "HOME=/h", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"}) {
		t.Fatalf("got %q", got)
	}
}

func TestStreamParser(t *testing.T) {
	data, err := os.ReadFile("testdata/stream.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	store := runs.NewMemStore()
	run, _ := store.Create(runs.Run{Task: "t", Source: "console", Model: "claude-code"})
	start := time.Unix(1000, 0)
	p := newStreamParser(store, run.ID, start)
	// Arrival times, one per line: 1s apart from the start.
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		p.Line([]byte(line), start.Add(time.Duration(i+1)*time.Second))
	}
	p.Close()
	got, _ := store.Get(run.ID)
	type row struct {
		kind, name   string
		lat, in, out int
		err          string
	}
	var rows []row
	for _, s := range got.Steps {
		rows = append(rows, row{s.Kind, s.Name, s.LatencyMS, s.TokensIn, s.TokensOut, s.Error})
	}
	// Lines (1-based arrival seconds): 3 assistant, 4 t1 result, 5 t2 result, 7 result.
	want := []row{
		{"model", "assistant", 3000, 0, 0, ""},
		{"tool", "Read", 1000, 0, 0, ""},
		{"tool", "Write", 2000, 0, 0, "permission denied"},
		{"model", "result", 7000, 60, 5, ""},
		{"tool", "Glob", 0, 0, 0, "no tool result"},
	}
	if !slices.Equal(rows, want) {
		t.Fatalf("got %+v\nwant %+v", rows, want)
	}
	var out map[string]any
	if err := json.Unmarshal(got.Steps[3].Output, &out); err != nil || out["total_cost_usd"] != 0.11 || out["result"] != "All done" || out["subtype"] != "success" {
		t.Fatalf("result output %s (%v)", got.Steps[3].Output, err)
	}
	if string(got.Steps[1].Input) != `{"file_path":"a.txt"}` || string(got.Steps[1].Output) != `{"content":"file text"}` {
		t.Errorf("tool step %s / %s", got.Steps[1].Input, got.Steps[1].Output)
	}
	if !p.gotResult || !p.success {
		t.Errorf("gotResult=%v success=%v", p.gotResult, p.success)
	}
}

func TestStreamParserErrorResult(t *testing.T) {
	store := runs.NewMemStore()
	run, _ := store.Create(runs.Run{Task: "t", Source: "console", Model: "claude-code"})
	p := newStreamParser(store, run.ID, time.Now())
	p.Line([]byte(`{"type":"result","subtype":"error_max_turns","is_error":true}`), time.Now())
	if !p.gotResult || p.success {
		t.Fatalf("gotResult=%v success=%v", p.gotResult, p.success)
	}
}

// fakeEnv is a launcher wired to the fake claude CLI.
type fakeEnv struct {
	l     *Launcher
	store *runs.MemStore
	out   string
}

func newFakeEnv(t *testing.T) *fakeEnv {
	t.Helper()
	script, err := filepath.Abs("testdata/fake_claude.py")
	if err != nil {
		t.Fatal(err)
	}
	stream, _ := filepath.Abs("testdata/stream.jsonl")
	e := &fakeEnv{store: runs.NewMemStore(), out: filepath.Join(t.TempDir(), "out")}
	t.Setenv("FAKE_CLAUDE_OUT", e.out)
	t.Setenv("FAKE_CLAUDE_STREAM", stream)
	t.Setenv("CONSOLE_LAUNCH_TOKEN", "secret")
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	e.l = New(e.store)
	e.l.ClaudeCode = true
	e.l.Claude = script
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		e.l.Shutdown(ctx)
	})
	return e
}

type fakeSeen struct {
	Argv     []string `json:"argv"`
	Cwd      string   `json:"cwd"`
	HasToken bool     `json:"has_token"`
	HasKey   bool     `json:"has_api_key"`
	StdinEOF bool     `json:"stdin_eof"`
	Settings string   `json:"settings"`
}

func (e *fakeEnv) seen(t *testing.T) fakeSeen {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, _ := os.ReadFile(e.out)
		if len(b) > 0 {
			var s fakeSeen
			if err := json.Unmarshal(b, &s); err != nil {
				t.Fatal(err)
			}
			return s
		}
		if time.Now().After(deadline) {
			t.Fatal("fake claude never ran")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (e *fakeEnv) start(t *testing.T, sandbox, task string) string {
	t.Helper()
	if err := e.l.Reserve(1); err != nil {
		t.Fatal(err)
	}
	run, _ := e.store.Create(runs.Run{Task: task, Source: "console", Model: "claude-code"})
	e.l.Start(run.ID, Model{Name: "claude-code", Provider: "claude-code", Arg: "claude-code", Sandbox: sandbox}, task)
	return run.ID
}

func (e *fakeEnv) waitFinished(t *testing.T, id string) runs.Run {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		r, _ := e.store.Get(id)
		if r.Status != "running" && r.Status != "" {
			// The slot is released right after Finish.
			time.Sleep(50 * time.Millisecond)
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not finish (status %q)", id, r.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func assertGone(t *testing.T, workDir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Dir(workDir)); !os.IsNotExist(err) {
		t.Errorf("scratch dir %s still exists (err %v)", filepath.Dir(workDir), err)
	}
}

func TestClaudeRunSuccess(t *testing.T) {
	e := newFakeEnv(t)
	task := "--dangerously-skip-permissions; rm -rf ~"
	id := e.start(t, SandboxReadOnly, task)
	r := e.waitFinished(t, id)
	if r.Status != "done" || r.EvalResult != "" {
		t.Fatalf("status %q eval %q, want done with no eval", r.Status, r.EvalResult)
	}
	if len(r.Steps) != 5 || r.Steps[3].Name != "result" {
		t.Fatalf("steps %+v", r.Steps)
	}
	s := e.seen(t)
	settings := filepath.Join(filepath.Dir(s.Cwd), "settings.json")
	if want := claudeArgs(task, SandboxReadOnly, settings); !slices.Equal(s.Argv, want) {
		t.Errorf("argv %q, want %q", s.Argv, want)
	}
	if i := slices.Index(s.Argv, task); i != len(s.Argv)-1 || s.Argv[i-1] != "--" {
		t.Errorf("task not last after --: %q", s.Argv)
	}
	if s.Settings != `{"disableAllHooks":true}` {
		t.Errorf("settings %q", s.Settings)
	}
	if strings.HasPrefix(settings, s.Cwd+string(filepath.Separator)) || filepath.Base(s.Cwd) != "work" {
		t.Errorf("settings %s must be outside cwd %s", settings, s.Cwd)
	}
	if s.HasToken || s.HasKey {
		t.Errorf("env leaked: token=%v key=%v", s.HasToken, s.HasKey)
	}
	if !s.StdinEOF {
		t.Error("stdin was not at EOF")
	}
	assertGone(t, s.Cwd)
	if err := e.l.Reserve(e.l.MaxConcurrent); err != nil {
		t.Errorf("slot leaked: %v", err)
	}
}

func TestClaudeRunFailures(t *testing.T) {
	t.Run("non-zero exit", func(t *testing.T) {
		e := newFakeEnv(t)
		t.Setenv("FAKE_CLAUDE_EXIT", "3")
		r := e.waitFinished(t, e.start(t, SandboxReadOnly, "t"))
		last := r.Steps[len(r.Steps)-1]
		if r.Status != "failed" || last.Name != "claude_exit" || last.Error != "claude exited with status 3" {
			t.Fatalf("status %s last %+v", r.Status, last)
		}
		assertGone(t, e.seen(t).Cwd)
	})
	t.Run("no result", func(t *testing.T) {
		e := newFakeEnv(t)
		t.Setenv("FAKE_CLAUDE_STREAM", "")
		r := e.waitFinished(t, e.start(t, SandboxReadOnly, "t"))
		if r.Status != "failed" || len(r.Steps) != 1 || r.Steps[0].Error != "no result event" {
			t.Fatalf("status %s steps %+v", r.Status, r.Steps)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		e := newFakeEnv(t)
		t.Setenv("FAKE_CLAUDE_SLEEP", "1")
		e.l.ClaudeTimeout = 500 * time.Millisecond
		r := e.waitFinished(t, e.start(t, SandboxReadOnly, "t"))
		last := r.Steps[len(r.Steps)-1]
		if r.Status != "failed" || !strings.HasPrefix(last.Error, "timeout after") {
			t.Fatalf("status %s last %+v", r.Status, last)
		}
		assertGone(t, e.seen(t).Cwd)
	})
	t.Run("spawn failure", func(t *testing.T) {
		e := newFakeEnv(t)
		e.l.Claude = "/no/such/claude"
		r := e.waitFinished(t, e.start(t, SandboxReadOnly, "t"))
		if r.Status != "failed" || r.Steps[0].Error != "failed to start" {
			t.Fatalf("status %s steps %+v", r.Status, r.Steps)
		}
		if err := e.l.Reserve(e.l.MaxConcurrent); err != nil {
			t.Errorf("slot leaked: %v", err)
		}
	})
}

func TestClaudeShutdown(t *testing.T) {
	e := newFakeEnv(t)
	t.Setenv("FAKE_CLAUDE_SLEEP", "1")
	id := e.start(t, SandboxWorkspaceWrite, "t")
	s := e.seen(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e.l.Shutdown(ctx)
	if r, _ := e.store.Get(id); r.Status != "failed" {
		t.Errorf("status %s, want failed", r.Status)
	}
	assertGone(t, s.Cwd)
	if len(e.l.Pids()) != 0 {
		t.Error("children still tracked")
	}
}
