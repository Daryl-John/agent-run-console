package httpapi

import (
	"bytes"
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

	"github.com/Daryl-John/agent-run-console/api/internal/launch"
	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

type launchEnv struct {
	store    *runs.MemStore
	prompts  *prompts.MemStore
	launcher *launch.Launcher
	h        http.Handler
}

func newLaunchEnv(t *testing.T, script string) *launchEnv {
	t.Helper()
	e := &launchEnv{store: runs.NewMemStore(), prompts: prompts.NewMemStore()}
	e.launcher = launch.New(e.store)
	e.launcher.Script = script
	e.launcher.OllamaModels = []string{"llama3"}
	e.h = New(e.store, e.prompts, e.launcher)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		e.launcher.Shutdown(ctx)
	})
	return e
}

func helperScript(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("testdata/argv_helper.py")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func launchReq(t *testing.T, h http.Handler, remote, contentType string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/launch", bytes.NewReader(b))
	req.RemoteAddr = remote
	req.Host = "localhost:8080"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func launchLocal(t *testing.T, h http.Handler, body any) *httptest.ResponseRecorder {
	t.Helper()
	return launchReq(t, h, "127.0.0.1:5000", "application/json", body)
}

type launchResp struct {
	BatchID  string   `json:"batch_id"`
	PromptID string   `json:"prompt_id"`
	RunIDs   []string `json:"run_ids"`
}

func (e *launchEnv) counts(t *testing.T) (nRuns, nPrompts, nBatches int) {
	t.Helper()
	rs, _ := e.store.List("")
	ps, _ := e.prompts.List()
	for _, p := range ps {
		bs, _ := e.prompts.ListBatches(p.ID)
		nBatches += len(bs)
	}
	return len(rs), len(ps), nBatches
}

func (e *launchEnv) assertNothingCreated(t *testing.T) {
	t.Helper()
	if r, p, b := e.counts(t); r+p+b != 0 {
		t.Fatalf("created runs=%d prompts=%d batches=%d, want none", r, p, b)
	}
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func runStatus(e *launchEnv, id string) string {
	r, err := e.store.Get(id)
	if err != nil {
		return "missing"
	}
	return r.Status
}

func TestLaunchMockEndToEnd(t *testing.T) {
	script, _ := filepath.Abs("../../../runner/runner.py")
	e := newLaunchEnv(t, script)
	srv := httptest.NewServer(e.h)
	defer srv.Close()
	e.launcher.BaseURL = srv.URL

	body := `{"task":"Triage support ticket","models":["mock","mock:b"]}`
	res, err := srv.Client().Post(srv.URL+"/api/launch", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got launchResp
	_ = json.NewDecoder(res.Body).Decode(&got)
	if res.StatusCode != http.StatusCreated || len(got.RunIDs) != 2 {
		t.Fatalf("got %d %+v", res.StatusCode, got)
	}
	bs, _ := e.prompts.ListBatches(got.PromptID)
	if len(bs) != 1 || bs[0].ID != got.BatchID || strings.Join(bs[0].RunIDs, ",") != strings.Join(got.RunIDs, ",") {
		t.Fatalf("batches = %+v, want one with run ids %v", bs, got.RunIDs)
	}
	for i, want := range []string{"mock", "mock:b"} {
		if r, _ := e.store.Get(got.RunIDs[i]); r.Model != want || r.Source != "console" {
			t.Errorf("run %d = %+v", i, r)
		}
	}
	waitFor(t, "both runs to finish", 30*time.Second, func() bool {
		return runStatus(e, got.RunIDs[0]) != "running" && runStatus(e, got.RunIDs[1]) != "running"
	})
	// The demo tools fail 20% of the time on purpose, so passed or failed both count.
	for _, id := range got.RunIDs {
		if r, _ := e.store.Get(id); len(r.Steps) == 0 {
			t.Errorf("run %s has no steps", id)
		}
	}
}

func TestLaunchRejectsBadModels(t *testing.T) {
	out := filepath.Join(t.TempDir(), "argv")
	t.Setenv("ARGV_HELPER_OUT", out)
	e := newLaunchEnv(t, helperScript(t))
	cases := [][]string{
		{"anthropic"}, {"ollama:x"}, {"-x"}, {"mock; rm -rf /"}, {"mock:"}, {"mock:-a"}, {"ollama:"},
		{}, nil, {"mock", "mock"}, {"mock", "mock:a", "mock:b", "mock:c", "mock:d"},
	}
	for _, models := range cases {
		rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": models})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("models %q: want 400, got %d", models, rec.Code)
		}
	}
	for _, body := range []any{
		map[string]any{"models": []string{"mock"}},
		map[string]any{"task": "t", "prompt_id": "p", "models": []string{"mock"}},
		map[string]any{"task": "  ", "models": []string{"mock"}},
	} {
		if rec := launchLocal(t, e.h, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%v: want 400, got %d", body, rec.Code)
		}
	}
	e.assertNothingCreated(t)
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a process was started: %v", err)
	}
	// The blank-task case reserved slots; they must be back.
	if err := e.launcher.Reserve(e.launcher.MaxConcurrent); err != nil {
		t.Errorf("slots leaked: %v", err)
	}
}

func TestLaunchOllamaAllowlisted(t *testing.T) {
	out := filepath.Join(t.TempDir(), "argv")
	t.Setenv("ARGV_HELPER_OUT", out)
	e := newLaunchEnv(t, helperScript(t))
	if rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"ollama:llama3"}}); rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "argv file", 10*time.Second, func() bool { b, _ := os.ReadFile(out); return len(b) > 0 })
	b, _ := os.ReadFile(out)
	var argv []string
	_ = json.Unmarshal(b, &argv)
	if len(argv) != 4 || argv[1] != "--provider=ollama" || argv[2] != "--model=llama3" {
		t.Fatalf("argv = %q", argv)
	}
}

func TestLaunchOpenRouterAllowlisted(t *testing.T) {
	const sentinel = "sk-or-test-SENTINEL"
	out := filepath.Join(t.TempDir(), "argv")
	t.Setenv("ARGV_HELPER_OUT", out)
	envOut := filepath.Join(t.TempDir(), "env.txt")
	t.Setenv("ARGV_HELPER_ENV_OUT", envOut)
	t.Setenv("OPENROUTER_API_KEY", sentinel)
	e := newTokenEnv(t, helperScript(t))
	e.launcher.OpenRouterModels = []string{"vendor/model:free"}
	e.launcher.OpenRouterKeySet = true
	if rec := launchWithToken(t, e.h, testLaunchToken, map[string]any{"task": "t", "models": []string{"openrouter:vendor/model:free"}}); rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "argv file", 10*time.Second, func() bool { b, _ := os.ReadFile(out); return len(b) > 0 })
	b, _ := os.ReadFile(out)
	var argv []string
	_ = json.Unmarshal(b, &argv)
	if len(argv) != 4 || argv[1] != "--provider=openrouter" || argv[2] != "--model=vendor/model:free" {
		t.Fatalf("argv = %q", argv)
	}
	for _, a := range argv {
		if strings.Contains(a, sentinel) {
			t.Fatalf("key in argv: %q", argv)
		}
	}
	waitFor(t, "child env record", 10*time.Second, func() bool {
		b, _ := os.ReadFile(envOut)
		return strings.Count(string(b), "\n") >= 2
	})
	if b, _ := os.ReadFile(envOut); !strings.Contains(string(b), "has_openrouter_key=True\n") {
		t.Fatalf("child env record = %q, want has_openrouter_key=True", b)
	}
}

func TestLaunchMockDropsOpenRouterKey(t *testing.T) {
	envOut := filepath.Join(t.TempDir(), "env.txt")
	t.Setenv("ARGV_HELPER_ENV_OUT", envOut)
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-SENTINEL")
	e := newTokenEnv(t, helperScript(t))
	if rec := launchWithToken(t, e.h, testLaunchToken, map[string]any{"task": "t", "models": []string{"mock"}}); rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "child env record", 10*time.Second, func() bool {
		b, _ := os.ReadFile(envOut)
		return strings.Count(string(b), "\n") >= 2
	})
	if b, _ := os.ReadFile(envOut); !strings.Contains(string(b), "has_openrouter_key=False\n") {
		t.Fatalf("child env record = %q, want has_openrouter_key=False", b)
	}
}

func TestLaunchOpenRouterRejected(t *testing.T) {
	out := filepath.Join(t.TempDir(), "argv")
	t.Setenv("ARGV_HELPER_OUT", out)
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-SENTINEL")
	e := newTokenEnv(t, helperScript(t))
	e.launcher.OpenRouterModels = []string{"vendor/model"}
	e.launcher.OpenRouterKeySet = true
	if rec := launchWithToken(t, e.h, testLaunchToken, map[string]any{"task": "t", "models": []string{"openrouter:other/model"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("unlisted: want 400, got %d", rec.Code)
	}
	if rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"openrouter:vendor/model"}}); rec.Code != http.StatusForbidden {
		t.Errorf("no token: want 403, got %d", rec.Code)
	}
	e.launcher.OpenRouterKeySet = false
	if rec := launchWithToken(t, e.h, testLaunchToken, map[string]any{"task": "t", "models": []string{"openrouter:vendor/model"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("key unset: want 400, got %d", rec.Code)
	}
	e.assertNothingCreated(t)
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a process was started: %v", err)
	}
}

func TestLaunchShellMetacharactersAreNotInterpreted(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "argv")
	t.Setenv("ARGV_HELPER_OUT", out)
	script := helperScript(t)
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	e := newLaunchEnv(t, script)
	task := "--rm $(touch PWNED) `id` ; echo \"a\" | cat 'b' & > out\nline2"
	rec := launchLocal(t, e.h, map[string]any{"task": task, "models": []string{"mock"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "argv file", 10*time.Second, func() bool { b, _ := os.ReadFile(out); return len(b) > 0 })
	b, _ := os.ReadFile(out)
	var argv []string
	if err := json.Unmarshal(bytes.TrimSpace(b), &argv); err != nil {
		t.Fatal(err)
	}
	if len(argv) != 4 || argv[3] != "--task="+task {
		t.Fatalf("argv = %q, want task %q", argv, "--task="+task)
	}
	for _, name := range []string{"PWNED", "out"} {
		for _, d := range []string{dir, os.TempDir()} {
			if _, err := os.Stat(filepath.Join(d, name)); err == nil {
				t.Errorf("%s exists in %s", name, d)
			}
		}
	}
}

func TestLaunchRejectsNonLoopback(t *testing.T) {
	e := newLaunchEnv(t, helperScript(t))
	b, _ := json.Marshal(map[string]any{"task": "t", "models": []string{"mock"}})
	req := httptest.NewRequest("POST", "/api/launch", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	if req.RemoteAddr != "192.0.2.1:1234" {
		t.Fatalf("unexpected default RemoteAddr %s", req.RemoteAddr)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403, got %d", rec.Code)
	}
	if rec := launchReq(t, e.h, "garbage", "application/json", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Errorf("bad RemoteAddr: want 403, got %d", rec.Code)
	}
	e.assertNothingCreated(t)
}

func TestLaunchUnknownPrompt(t *testing.T) {
	e := newLaunchEnv(t, helperScript(t))
	rec := launchLocal(t, e.h, map[string]any{"prompt_id": "nope", "models": []string{"mock"}})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
	e.assertNothingCreated(t)
}

func TestLaunchExistingPrompt(t *testing.T) {
	t.Setenv("ARGV_HELPER_OUT", filepath.Join(t.TempDir(), "argv"))
	e := newLaunchEnv(t, helperScript(t))
	p, _ := e.prompts.Create(prompts.Prompt{Name: "n", Task: "saved task"})
	rec := launchLocal(t, e.h, map[string]any{"prompt_id": p.ID, "models": []string{"mock", "mock:b"}})
	var got launchResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusCreated || got.PromptID != p.ID || len(got.RunIDs) != 2 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if r, _ := e.store.Get(got.RunIDs[1]); r.Task != "saved task" || r.Model != "mock:b" {
		t.Errorf("run = %+v", r)
	}
	if ps, _ := e.prompts.List(); len(ps) != 1 {
		t.Errorf("prompts = %d, want 1", len(ps))
	}
}

func TestLaunchTaskPromptName(t *testing.T) {
	t.Setenv("ARGV_HELPER_OUT", filepath.Join(t.TempDir(), "argv"))
	e := newLaunchEnv(t, helperScript(t))
	long := strings.Repeat("é", 80)
	rec := launchLocal(t, e.h, map[string]any{"task": "  " + long + "\nsecond line", "models": []string{"mock"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	ps, _ := e.prompts.List()
	if len(ps) != 1 || ps[0].Name != strings.Repeat("é", 60) || ps[0].Task != long+"\nsecond line" {
		t.Fatalf("prompts = %+v", ps)
	}
}

func TestLaunchConcurrencyCap(t *testing.T) {
	out := filepath.Join(t.TempDir(), "argv")
	t.Setenv("ARGV_HELPER_OUT", out)
	t.Setenv("ARGV_HELPER_SLEEP", "1")
	e := newLaunchEnv(t, helperScript(t))
	e.launcher.MaxConcurrent = 1

	rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"mock"}})
	var first launchResp
	_ = json.Unmarshal(rec.Body.Bytes(), &first)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first: got %d %s", rec.Code, rec.Body)
	}
	runsBefore, promptsBefore, batchesBefore := e.counts(t)
	if rec := launchLocal(t, e.h, map[string]any{"task": "t2", "models": []string{"mock"}}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second: want 429, got %d %s", rec.Code, rec.Body)
	}
	if r, p, b := e.counts(t); r != runsBefore || p != promptsBefore || b != batchesBefore {
		t.Fatalf("429 launch created something: %d %d %d", r, p, b)
	}
	// Free the slot by killing the sleeping child, then launch again.
	pids := e.launcher.Pids()
	if len(pids) != 1 {
		t.Fatalf("pids = %v, want 1", pids)
	}
	_ = syscall.Kill(pids[0], syscall.SIGKILL)
	waitFor(t, "first run to end", 10*time.Second, func() bool { return runStatus(e, first.RunIDs[0]) == "failed" })
	waitFor(t, "a free slot", 10*time.Second, func() bool {
		return launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"mock"}}).Code == http.StatusCreated
	})
}

func TestLaunchSlotFreedWhenChildExits(t *testing.T) {
	t.Setenv("ARGV_HELPER_OUT", filepath.Join(t.TempDir(), "argv"))
	e := newLaunchEnv(t, helperScript(t))
	e.launcher.MaxConcurrent = 1
	for i := 0; i < 3; i++ {
		waitFor(t, "free slot", 10*time.Second, func() bool {
			rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"mock"}})
			return rec.Code == http.StatusCreated
		})
	}
}

func TestLaunchSpawnFailures(t *testing.T) {
	t.Run("python missing", func(t *testing.T) {
		e := newLaunchEnv(t, helperScript(t))
		e.launcher.Python = "/no/such/python"
		rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"mock", "mock:b"}})
		var got launchResp
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusCreated || len(got.RunIDs) != 2 {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
		for _, id := range got.RunIDs {
			if s := runStatus(e, id); s != "failed" {
				t.Errorf("run %s status %s, want failed", id, s)
			}
		}
		if err := e.launcher.Reserve(e.launcher.MaxConcurrent); err != nil {
			t.Errorf("slots leaked: %v", err)
		}
	})
	t.Run("script missing", func(t *testing.T) {
		e := newLaunchEnv(t, "/no/such/script.py")
		rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"mock"}})
		var got launchResp
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusCreated {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
		waitFor(t, "run to fail", 15*time.Second, func() bool { return runStatus(e, got.RunIDs[0]) == "failed" })
	})
}

func TestLaunchShutdownStopsChildren(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "argv")
	t.Setenv("ARGV_HELPER_OUT", out)
	t.Setenv("ARGV_HELPER_SLEEP", "1")
	e := newLaunchEnv(t, helperScript(t))
	rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"mock"}})
	var got launchResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "child to start", 10*time.Second, func() bool { b, _ := os.ReadFile(out); return len(b) > 0 })
	pids := e.launcher.Pids()
	if len(pids) != 1 {
		t.Fatalf("pids = %v, want 1", pids)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e.launcher.Shutdown(ctx)
	if err := syscall.Kill(pids[0], 0); err == nil {
		t.Errorf("pid %d still alive", pids[0])
	}
	if s := runStatus(e, got.RunIDs[0]); s != "failed" {
		t.Errorf("run status %s, want failed", s)
	}
	if n := len(e.launcher.Pids()); n != 0 {
		t.Errorf("%d children still tracked", n)
	}
}

func TestLaunchWrongContentType(t *testing.T) {
	e := newLaunchEnv(t, helperScript(t))
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded", "application/jsonx"} {
		rec := launchReq(t, e.h, "127.0.0.1:5000", ct, map[string]any{"task": "t", "models": []string{"mock"}})
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("Content-Type %q: want 415, got %d", ct, rec.Code)
		}
	}
	if rec := launchReq(t, e.h, "127.0.0.1:5000", "application/json; charset=utf-8", map[string]any{"models": []string{"mock"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("charset param: want 400 (past the content type check), got %d", rec.Code)
	}
	e.assertNothingCreated(t)
}

// launchWithHost sends a valid launch body from a loopback peer with the given Host.
func launchWithHost(t *testing.T, h http.Handler, host string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"task": "t", "models": []string{"mock"}})
	req := httptest.NewRequest("POST", "/api/launch", bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:5000"
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertHostRejected(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403, got %d: %s", rec.Code, rec.Body)
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out["error"] == "" {
		t.Errorf("want JSON error body, got %q", rec.Body)
	}
}

func TestLaunchAllowedHosts(t *testing.T) {
	for _, host := range []string{"localhost", "localhost:8080", "127.0.0.1", "127.0.0.1:8080", "[::1]", "[::1]:8080", "LocalHost:8080"} {
		t.Run(host, func(t *testing.T) {
			e := newLaunchEnv(t, helperScript(t))
			if rec := launchWithHost(t, e.h, host, nil); rec.Code != http.StatusCreated {
				t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestLaunchRejectsBadHosts(t *testing.T) {
	for _, host := range []string{"evil.example", "evil.example:8080", "", "localhost.evil.example", "127.0.0.1.nip.io", "::1", "localhost.", "localhost:"} {
		t.Run("host="+host, func(t *testing.T) {
			e := newLaunchEnv(t, helperScript(t))
			assertHostRejected(t, launchWithHost(t, e.h, host, nil))
			e.assertNothingCreated(t)
		})
	}
}

func TestLaunchIgnoresForwardingHeaders(t *testing.T) {
	e := newLaunchEnv(t, helperScript(t))
	rec := launchWithHost(t, e.h, "evil.example:8080", map[string]string{
		"X-Forwarded-Host": "localhost",
		"Forwarded":        "host=localhost",
		"X-Forwarded-For":  "127.0.0.1",
	})
	assertHostRejected(t, rec)
	e.assertNothingCreated(t)
}

func TestLaunchNonLoopbackWithAllowedHost(t *testing.T) {
	e := newLaunchEnv(t, helperScript(t))
	rec := launchReq(t, e.h, "192.0.2.1:1234", "application/json", map[string]any{"task": "t", "models": []string{"mock"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403, got %d", rec.Code)
	}
	e.assertNothingCreated(t)
}
