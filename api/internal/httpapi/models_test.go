package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Daryl-John/agent-run-console/api/internal/launch"
	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func getModels(t *testing.T, l *launch.Launcher) *httptest.ResponseRecorder {
	t.Helper()
	h := New(runs.NewMemStore(), prompts.NewMemStore(), l)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/models", nil))
	return rec
}

func TestListModels(t *testing.T) {
	l := &launch.Launcher{
		OllamaModels: []string{"llama3"}, OpenRouterModels: []string{"x/y"}, ClaudeCode: true,
	}
	rec := getModels(t, l)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	want := `[{"name":"mock","provider":"mock","enabled":true},` +
		`{"name":"ollama:llama3","provider":"ollama","enabled":true},` +
		`{"name":"openrouter:x/y","provider":"openrouter","enabled":false},` +
		`{"name":"claude-code","provider":"claude-code","enabled":true},` +
		`{"name":"codex","provider":"codex","enabled":false}]`
	if strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("got %s", rec.Body)
	}
}

func TestListModelsNoSentinel(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sentinel-key")
	l := &launch.Launcher{
		LaunchToken: "sentinel-token", Python: "sentinel-python", Script: "sentinel-script",
		Claude: "sentinel-claude", CodexBin: "sentinel-codex", BaseURL: "sentinel-base",
		OpenRouterModels: []string{"x/y"}, OpenRouterKeySet: true, ClaudeCode: true, CodexEnabled: true,
	}
	rec := getModels(t, l)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "sentinel") {
		t.Fatalf("response leaks a sentinel: %s", rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"openrouter:x/y","provider":"openrouter","enabled":true`) {
		t.Fatalf("openrouter should be enabled: %s", rec.Body)
	}
}
