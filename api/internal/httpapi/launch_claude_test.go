package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// newClaudeEnv is a launch env whose claude CLI is the fake from the launch package.
func newClaudeEnv(t *testing.T, flag bool, token string) *launchEnv {
	t.Helper()
	script, err := filepath.Abs("../launch/testdata/fake_claude.py")
	if err != nil {
		t.Fatal(err)
	}
	stream, _ := filepath.Abs("../launch/testdata/stream.jsonl")
	t.Setenv("FAKE_CLAUDE_STREAM", stream)
	e := newLaunchEnv(t, helperScript(t))
	e.launcher.ClaudeCode = flag
	e.launcher.Claude = script
	if token != "" {
		e.launcher.LaunchToken, e.launcher.LaunchTokenConfigured = token, true
	}
	return e
}

func claudeLaunch(t *testing.T, e *launchEnv, token string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body["models"] = []string{"claude-code"}
	if body["task"] == nil {
		body["task"] = "t"
	}
	return launchLocalToken(t, e.h, token, body)
}

func launchLocalToken(t *testing.T, h http.Handler, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/launch", bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:5000"
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Launch-Token", token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLaunchClaudeFlagOff(t *testing.T) {
	e := newClaudeEnv(t, false, "tok")
	if rec := claudeLaunch(t, e, "tok", map[string]any{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	e.assertNothingCreated(t)
}

func TestLaunchClaudeNoTokenConfigured(t *testing.T) {
	e := newClaudeEnv(t, true, "")
	if rec := claudeLaunch(t, e, "", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	e.assertNothingCreated(t)
}

func TestLaunchClaudeEndToEnd(t *testing.T) {
	e := newClaudeEnv(t, true, "tok")
	rec := claudeLaunch(t, e, "tok", map[string]any{"sandbox": "workspace-write"})
	var got launchResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusCreated || len(got.RunIDs) != 1 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "run done", 15*time.Second, func() bool { return runStatus(e, got.RunIDs[0]) == "done" })
	r, _ := e.store.Get(got.RunIDs[0])
	if r.Model != "claude-code" || len(r.Steps) != 5 || r.Steps[3].Name != "result" || r.Steps[3].TokensIn != 60 {
		t.Fatalf("run %+v", r)
	}
}

func TestLaunchClaudeBadSandbox(t *testing.T) {
	e := newClaudeEnv(t, true, "tok")
	for _, sb := range []string{"full", "READ-ONLY", "bypass"} {
		if rec := claudeLaunch(t, e, "tok", map[string]any{"sandbox": sb}); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d %s", sb, rec.Code, rec.Body)
		}
	}
	// Validated on every launch, not only claude-code ones.
	if rec := launchLocalToken(t, e.h, "tok", map[string]any{"task": "t", "models": []string{"mock"}, "sandbox": "full"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("mock: got %d %s", rec.Code, rec.Body)
	}
	e.assertNothingCreated(t)
}

func TestLaunchClaudeCountsTowardCap(t *testing.T) {
	e := newClaudeEnv(t, true, "tok")
	t.Setenv("FAKE_CLAUDE_SLEEP", "1")
	e.launcher.MaxConcurrent = 1
	if rec := claudeLaunch(t, e, "tok", map[string]any{}); rec.Code != http.StatusCreated {
		t.Fatalf("first: got %d %s", rec.Code, rec.Body)
	}
	if rec := claudeLaunch(t, e, "tok", map[string]any{}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second: want 429, got %d %s", rec.Code, rec.Body)
	}
}
