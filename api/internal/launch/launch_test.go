package launch

import (
	"errors"
	"slices"
	"testing"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func orLauncher(keySet bool, models ...string) *Launcher {
	return &Launcher{OpenRouterModels: models, OpenRouterKeySet: keySet, MaxPerLaunch: 4}
}

func TestParseModelOpenRouter(t *testing.T) {
	cases := []struct {
		name    string
		l       *Launcher
		in      string
		wantArg string
		ok      bool
	}{
		{"listed", orLauncher(true, "vendor/model"), "openrouter:vendor/model", "vendor/model", true},
		{"slash and colon id", orLauncher(true, "vendor/model:free"), "openrouter:vendor/model:free", "vendor/model:free", true},
		{"unlisted", orLauncher(true, "vendor/model"), "openrouter:other/model", "", false},
		{"key not set", orLauncher(false, "vendor/model"), "openrouter:vendor/model", "", false},
		{"empty allowlist", orLauncher(true), "openrouter:vendor/model", "", false},
		{"nothing after prefix", orLauncher(true, "vendor/model"), "openrouter:", "", false},
		{"no colon", orLauncher(true, "vendor/model"), "openrouter", "", false},
		{"wrong case", orLauncher(true, "vendor/model"), "OPENROUTER:vendor/model", "", false},
		{"leading space", orLauncher(true, "vendor/model"), "openrouter: vendor/model", "", false},
		{"no prefix", orLauncher(true, "vendor/model"), "vendor/model", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, ok := c.l.parseModel(c.in)
			if ok != c.ok {
				t.Fatalf("ok = %v, want %v (%+v)", ok, c.ok, m)
			}
			if !ok {
				return
			}
			if m.Provider != "openrouter" || m.Arg != c.wantArg || m.Name != c.in {
				t.Fatalf("got %+v", m)
			}
		})
	}
}

func TestParseModelsOpenRouter(t *testing.T) {
	l := orLauncher(true, "vendor/model:free")
	ms, err := l.ParseModels([]string{"openrouter:vendor/model:free", "mock"})
	if err != nil || len(ms) != 2 || ms[0].Arg != "vendor/model:free" || ms[0].Provider != "openrouter" {
		t.Fatalf("got %+v, %v", ms, err)
	}
	for _, in := range []string{"openrouter:x", "OPENROUTER:vendor/model:free", "vendor/model:free"} {
		if _, err := l.ParseModels([]string{in}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: err = %v, want ErrInvalid", in, err)
		}
	}
	if _, err := orLauncher(false, "vendor/model:free").ParseModels([]string{"openrouter:vendor/model:free"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("key unset: err = %v, want ErrInvalid", err)

	}
}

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

func TestRunnerEnv(t *testing.T) {
	in := []string{"PATH=/bin", "CONSOLE_LAUNCH_TOKEN=t", "OPENROUTER_API_KEY=r", "HOME=/h", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"}
	cases := []struct {
		provider string
		want     []string
	}{
		{"mock", []string{"PATH=/bin", "HOME=/h", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"}},
		{"ollama", []string{"PATH=/bin", "HOME=/h", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"}},
		{"openrouter", []string{"PATH=/bin", "OPENROUTER_API_KEY=r", "HOME=/h", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"}},
	}
	for _, c := range cases {
		t.Run(c.provider, func(t *testing.T) {
			if got := runnerEnv(in, c.provider); !slices.Equal(got, c.want) {
				t.Errorf("runnerEnv(%q) = %v, want %v", c.provider, got, c.want)
			}
		})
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
