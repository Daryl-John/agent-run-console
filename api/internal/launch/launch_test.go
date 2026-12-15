package launch

import (
	"slices"
	"testing"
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
