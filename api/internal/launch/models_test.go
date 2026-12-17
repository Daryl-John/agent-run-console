package launch

import "testing"

// TestModelsMatchParseModels keeps the listed enabled flags in step with parseModel and the token gate.
func TestModelsMatchParseModels(t *testing.T) {
	cases := map[string]*Launcher{
		"all off": {MaxPerLaunch: 4, OllamaModels: []string{"llama3"}, OpenRouterModels: []string{"x/y"}},
		"all on": {
			MaxPerLaunch: 4, OllamaModels: []string{"llama3", "qwen"}, OpenRouterModels: []string{"x/y"},
			OpenRouterKeySet: true, ClaudeCode: true, CodexEnabled: true,
		},
		"all on with token": {
			MaxPerLaunch: 4, OllamaModels: []string{"llama3", "qwen"}, OpenRouterModels: []string{"x/y"},
			OpenRouterKeySet: true, ClaudeCode: true, CodexEnabled: true, LaunchTokenConfigured: true,
		},
		"all on without token": {
			MaxPerLaunch: 4, OllamaModels: []string{"llama3", "qwen"}, OpenRouterModels: []string{"x/y"},
			OpenRouterKeySet: true, ClaudeCode: true, CodexEnabled: true, LaunchTokenConfigured: false,
		},
		"openrouter without key": {MaxPerLaunch: 4, OpenRouterModels: []string{"a/b", "c/d"}},
		"claude only":            {MaxPerLaunch: 4, ClaudeCode: true},
	}
	for name, l := range cases {
		t.Run(name, func(t *testing.T) {
			for _, e := range l.Models() {
				ms, err := l.ParseModels([]string{e.Name})
				want := err == nil && (!ms[0].NeedsToken() || l.LaunchTokenConfigured)
				if want != e.Enabled {
					t.Errorf("%s: enabled=%v but want %v (ParseModels err=%v)", e.Name, e.Enabled, want, err)
				}
			}
		})
	}
}

func TestModelsTokenGate(t *testing.T) {
	for _, configured := range []bool{false, true} {
		l := &Launcher{
			MaxPerLaunch: 4, OpenRouterModels: []string{"x/y"}, OpenRouterKeySet: true,
			ClaudeCode: true, CodexEnabled: true, LaunchTokenConfigured: configured,
		}
		for _, e := range l.Models() {
			gated := e.Provider == "openrouter" || e.Provider == "claude-code" || e.Provider == "codex"
			switch {
			case gated && !configured:
				if e.Enabled || e.Reason != "needs CONSOLE_LAUNCH_TOKEN" {
					t.Errorf("%s without token: %+v", e.Name, e)
				}
			default:
				if !e.Enabled || e.Reason != "" {
					t.Errorf("%s configured=%v: %+v", e.Name, configured, e)
				}
			}
		}
	}
}
