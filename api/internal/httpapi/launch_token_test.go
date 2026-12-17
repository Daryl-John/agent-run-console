package httpapi

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testLaunchToken = "s3cret-launch-token-0123456789abcdef"

func newTokenEnv(t *testing.T, script string) *launchEnv {
	t.Helper()
	e := newLaunchEnv(t, script)
	e.launcher.LaunchToken = testLaunchToken
	e.launcher.LaunchTokenConfigured = true
	return e
}

func launchWithToken(t *testing.T, h http.Handler, token string, body any) *httptest.ResponseRecorder {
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

func (e *launchEnv) assertNothingStarted(t *testing.T) {
	t.Helper()
	e.assertNothingCreated(t)
	if pids := e.launcher.Pids(); len(pids) != 0 {
		t.Fatalf("pids = %v, want none", pids)
	}
}

func TestLaunchToken(t *testing.T) {
	body := map[string]any{"task": "t", "models": []string{"mock"}}
	same := strings.Repeat("x", len(testLaunchToken))
	for name, tc := range map[string]struct {
		token string
		want  int
	}{
		"missing":        {"", http.StatusForbidden},
		"wrong":          {"nope", http.StatusForbidden},
		"wrong same len": {same, http.StatusForbidden},
		"correct":        {testLaunchToken, http.StatusCreated},
	} {
		t.Run(name, func(t *testing.T) {
			e := newTokenEnv(t, helperScript(t))
			rec := launchWithToken(t, e.h, tc.token, body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d (%s), want %d", rec.Code, rec.Body, tc.want)
			}
			if tc.want == http.StatusForbidden {
				e.assertNothingStarted(t)
			}
		})
	}
}

func TestLaunchTokenUnsetMode(t *testing.T) {
	e := newLaunchEnv(t, helperScript(t))
	e.launcher.LaunchToken = "generated-token-value"
	if rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"mock"}}); rec.Code != http.StatusCreated {
		t.Fatalf("mock without token = %d (%s), want 201", rec.Code, rec.Body)
	}
	if rec := launchLocal(t, e.h, map[string]any{"task": "t", "models": []string{"ollama:llama3"}}); rec.Code != http.StatusCreated {
		t.Fatalf("ollama without token = %d (%s), want 201", rec.Code, rec.Body)
	}
}

func TestLaunchTokenNeverLeaks(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	e := newTokenEnv(t, helperScript(t))
	body := map[string]any{"task": "t", "models": []string{"mock"}}
	var all strings.Builder
	for _, tok := range []string{"", "wrong", testLaunchToken} {
		all.WriteString(launchWithToken(t, e.h, tok, body).Body.String())
	}
	all.WriteString(logs.String())
	if strings.Contains(all.String(), testLaunchToken) {
		t.Fatal("token appeared in a response body or log")
	}
}

func TestLaunchChildEnvHasNoToken(t *testing.T) {
	t.Setenv("CONSOLE_LAUNCH_TOKEN", testLaunchToken)
	if os.Getenv("CONSOLE_LAUNCH_TOKEN") == "" {
		t.Fatal("test process lacks the token")
	}
	out := filepath.Join(t.TempDir(), "env.txt")
	t.Setenv("ARGV_HELPER_ENV_OUT", out)
	e := newTokenEnv(t, helperScript(t))
	if rec := launchWithToken(t, e.h, testLaunchToken, map[string]any{"task": "t", "models": []string{"mock"}}); rec.Code != http.StatusCreated {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body)
	}
	waitFor(t, "child env record", 10*time.Second, func() bool {
		b, _ := os.ReadFile(out)
		return strings.HasSuffix(string(b), "\n") && strings.Count(string(b), "\n") >= 2
	})
	if b, _ := os.ReadFile(out); !strings.Contains(string(b), "has_token=False\n") {
		t.Fatalf("child env record = %q, want has_token=False", b)
	}
}
