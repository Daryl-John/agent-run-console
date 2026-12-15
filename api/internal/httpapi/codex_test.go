package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

const codexToken = "tok"

// codexEnv runs the launcher against testdata/fake_codex.sh. The JSONL
// fixtures reflect `codex exec --json` output for codex-cli 0.173.0.
type codexEnv struct {
	*launchEnv
	argv, cwd, pid string
}

func newCodexEnv(t *testing.T, enabled bool) *codexEnv {
	t.Helper()
	e := &codexEnv{launchEnv: newLaunchEnv(t, helperScript(t))}
	bin, err := filepath.Abs("testdata/fake_codex.sh")
	if err != nil {
		t.Fatal(err)
	}
	e.launcher.CodexBin = bin
	e.launcher.CodexEnabled = enabled
	e.launcher.LaunchToken = codexToken
	e.launcher.LaunchTokenConfigured = true
	dir := t.TempDir()
	e.argv, e.cwd, e.pid = filepath.Join(dir, "argv"), filepath.Join(dir, "cwd"), filepath.Join(dir, "pid")
	t.Setenv("FAKE_CODEX_ARGV", e.argv)
	t.Setenv("FAKE_CODEX_CWD", e.cwd)
	t.Setenv("FAKE_CODEX_PID", e.pid)
	return e
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// post sends the launch with an optional token header.
func (e *codexEnv) post(t *testing.T, body map[string]any, token string) (code int, ids []string) {
	t.Helper()
	b := strings.NewReader(string(mustJSON(body)))
	req := httptest.NewRequest("POST", "/api/launch", b)
	req.RemoteAddr = "127.0.0.1:5000"
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Launch-Token", token)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	var got launchResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	return rec.Code, got.RunIDs
}

func (e *codexEnv) run(t *testing.T, body map[string]any) string {
	t.Helper()
	body["models"] = []string{"codex"}
	if _, ok := body["task"]; !ok {
		body["task"] = "t"
	}
	code, ids := e.post(t, body, codexToken)
	if code != http.StatusCreated || len(ids) != 1 {
		t.Fatalf("launch = %d %v", code, ids)
	}
	return ids[0]
}

func (e *codexEnv) wait(t *testing.T, id string) runs.Run {
	t.Helper()
	waitFor(t, "codex run to end", 10*time.Second, func() bool { return runStatus(e.launchEnv, id) != "running" })
	r, _ := e.store.Get(id)
	return r
}

func (e *codexEnv) args(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(e.argv)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

func (e *codexEnv) scratch(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(e.cwd)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func (e *codexEnv) assertCleanup(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("scratch dir %s still exists (err=%v)", dir, err)
	}
	if err := e.launcher.Reserve(e.launcher.MaxConcurrent); err != nil {
		t.Errorf("slots not freed: %v", err)
	} else {
		e.launcher.Release(e.launcher.MaxConcurrent)
	}
}

func lastStep(r runs.Run) runs.Step { return r.Steps[len(r.Steps)-1] }

func TestCodexFlagOffRejected(t *testing.T) {
	e := newCodexEnv(t, false)
	code, _ := e.post(t, map[string]any{"task": "t", "models": []string{"codex"}}, codexToken)
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400", code)
	}
	e.assertNothingCreated(t)
}

func TestCodexRequiresToken(t *testing.T) {
	e := newCodexEnv(t, true)
	for _, tok := range []string{"", "wrong"} {
		code, _ := e.post(t, map[string]any{"task": "t", "models": []string{"codex"}}, tok)
		if code != http.StatusForbidden {
			t.Errorf("token %q: code = %d, want 403", tok, code)
		}
	}
	e.assertNothingCreated(t)
}

func TestCodexBadSandbox(t *testing.T) {
	e := newCodexEnv(t, true)
	for _, models := range [][]string{{"codex"}, {"mock"}} {
		code, _ := e.post(t, map[string]any{"task": "t", "models": models, "sandbox": "danger-full-access"}, codexToken)
		if code != http.StatusBadRequest {
			t.Errorf("models %v: code = %d, want 400", models, code)
		}
	}
	e.assertNothingCreated(t)
}

func TestCodexArgv(t *testing.T) {
	e := newCodexEnv(t, true)
	cases := []struct{ sandbox, want, task string }{
		{"", "read-only", "list files"},
		{"read-only", "read-only", "list files"},
		{"workspace-write", "workspace-write", "list files"},
		{"", "read-only", "--dangerously-bypass-approvals-and-sandbox; rm -rf ~"},
		{"", "read-only", "$(touch x) `id` | sh"},
		{"", "read-only", "-h"},
		{"", "read-only", "resume"},
	}
	for _, c := range cases {
		id := e.run(t, map[string]any{"task": c.task, "sandbox": c.sandbox})
		r := e.wait(t, id)
		if r.Status != "done" {
			t.Fatalf("status = %s", r.Status)
		}
		dir := e.scratch(t)
		want := []string{"exec", "--json", "--ephemeral", "--skip-git-repo-check", "--sandbox", c.want, "-C", dir, "--", c.task}
		if got := e.args(t); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("argv = %q, want %q", got, want)
		}
		for _, a := range e.args(t)[:9] {
			if a == "--dangerously-bypass-approvals-and-sandbox" {
				t.Error("bypass flag passed")
			}
		}
		e.assertCleanup(t, dir)
	}
}

func TestCodexSuccessSteps(t *testing.T) {
	e := newCodexEnv(t, true)
	t.Setenv("FAKE_CODEX_FIXTURE", fixture(t, "codex_success.jsonl"))
	id := e.run(t, map[string]any{})
	r := e.wait(t, id)
	if r.Status != "done" || r.Source != "codex" || r.Model != "codex" {
		t.Fatalf("run = %+v", r)
	}
	if len(r.Steps) != 3 {
		t.Fatalf("steps = %+v", r.Steps)
	}
	cmd := r.Steps[0]
	if cmd.Kind != "tool" || cmd.Name != "command_execution" || cmd.Error != "" ||
		string(cmd.Input) != `{"command":"bash -lc ls"}` ||
		string(cmd.Output) != `{"exit_code":0,"output":"a.txt\n","status":"completed"}` {
		t.Errorf("command step = %+v (%s / %s)", cmd, cmd.Input, cmd.Output)
	}
	if msg := r.Steps[1]; msg.Kind != "model" || msg.Name != "agent_message" || string(msg.Output) != `{"text":"Done: one file."}` {
		t.Errorf("message step = %+v", msg)
	}
	if u := r.Steps[2]; u.Kind != "model" || u.Name != "turn_usage" || u.TokensIn != 1200 || u.TokensOut != 34 {
		t.Errorf("usage step = %+v", u)
	}
	e.assertCleanup(t, e.scratch(t))
}

func TestCodexFailures(t *testing.T) {
	cases := map[string]map[string]string{
		"non-zero exit": {"FAKE_CODEX_EXIT": "3"},
		"turn.failed":   {"FAKE_CODEX_FIXTURE": fixture(t, "codex_failed.jsonl")},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			e := newCodexEnv(t, true)
			for k, v := range env {
				t.Setenv(k, v)
			}
			r := e.wait(t, e.run(t, map[string]any{}))
			if r.Status != "failed" || r.EvalResult != "fail" {
				t.Fatalf("run = %s/%s", r.Status, r.EvalResult)
			}
			if s := lastStep(r); s.Name != "codex_exit" || s.Error == "" {
				t.Errorf("last step = %+v", s)
			}
			e.assertCleanup(t, e.scratch(t))
		})
	}
}

func TestCodexTimeout(t *testing.T) {
	e := newCodexEnv(t, true)
	e.launcher.CodexTimeout = 500 * time.Millisecond
	t.Setenv("FAKE_CODEX_SLEEP", "1")
	r := e.wait(t, e.run(t, map[string]any{}))
	if r.Status != "failed" {
		t.Fatalf("status = %s", r.Status)
	}
	if s := lastStep(r); s.Name != "codex_exit" || !strings.Contains(s.Error, "timed out") {
		t.Errorf("last step = %+v", s)
	}
	if p := e.launcher.Pids(); len(p) != 0 {
		t.Errorf("pids = %v", p)
	}
	b, _ := os.ReadFile(e.pid)
	var pid int
	for _, c := range strings.TrimSpace(string(b)) {
		pid = pid*10 + int(c-'0')
	}
	waitFor(t, "process group to exit", 5*time.Second, func() bool { return syscall.Kill(-pid, 0) != nil })
	e.assertCleanup(t, e.scratch(t))
}

func TestCodexShutdownRemovesScratch(t *testing.T) {
	e := newCodexEnv(t, true)
	t.Setenv("FAKE_CODEX_SLEEP", "1")
	id := e.run(t, map[string]any{})
	waitFor(t, "fake to start", 5*time.Second, func() bool { _, err := os.Stat(e.pid); return err == nil })
	dir := e.scratch(t)
	e.launcher.Shutdown(context.Background())
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("scratch dir exists after Shutdown (err=%v)", err)
	}
	if r, _ := e.store.Get(id); r.Status != "failed" {
		t.Errorf("status = %s", r.Status)
	}
	e.assertCleanup(t, dir)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
