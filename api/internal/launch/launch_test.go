package launch

import (
	"errors"
	"slices"
	"testing"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func TestNeedsToken(t *testing.T) {
	for provider, want := range map[string]bool{
		"mock": false, "ollama": false,
		"claude": true, "codex": true, "something-else": true, "": true,
	} {
		if got := (Model{Provider: provider}).NeedsToken(); got != want {
			t.Errorf("NeedsToken(%q) = %v, want %v", provider, got, want)
		}
	}
}

func TestChildEnvDropsToken(t *testing.T) {
	got := childEnv([]string{"A=1", "CONSOLE_LAUNCH_TOKEN=x", "B=2"})
	if !slices.Equal(got, []string{"A=1", "B=2"}) {
		t.Fatalf("childEnv = %v", got)
	}
}

func TestParseModelsCodex(t *testing.T) {
	l := New(runs.NewMemStore())
	if _, err := l.ParseModels([]string{"codex"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("flag off: err = %v, want ErrInvalid", err)
	}
	l.CodexEnabled = true
	ms, err := l.ParseModels([]string{"codex"})
	if err != nil || !ms[0].NeedsToken() || ms[0].Provider != "codex" {
		t.Fatalf("flag on: %+v, %v", ms, err)
	}
	for _, s := range []string{"codex:x", "Codex", "codex "} {
		if _, err := l.ParseModels([]string{s}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: err = %v, want ErrInvalid", s, err)
		}
	}
}
