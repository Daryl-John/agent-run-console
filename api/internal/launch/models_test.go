package launch

import "testing"

// TestModelsMatchParseModels keeps the listed enabled flags in step with parseModel.
func TestModelsMatchParseModels(t *testing.T) {
	cases := map[string]*Launcher{
		"all off": {MaxPerLaunch: 4, OllamaModels: []string{"llama3"}, OpenRouterModels: []string{"x/y"}},
		"all on": {
			MaxPerLaunch: 4, OllamaModels: []string{"llama3", "qwen"}, OpenRouterModels: []string{"x/y"},
			OpenRouterKeySet: true, ClaudeCode: true, CodexEnabled: true,
		},
		"openrouter without key": {MaxPerLaunch: 4, OpenRouterModels: []string{"a/b", "c/d"}},
		"claude only":            {MaxPerLaunch: 4, ClaudeCode: true},
	}
	for name, l := range cases {
		t.Run(name, func(t *testing.T) {
			for _, e := range l.Models() {
				_, err := l.ParseModels([]string{e.Name})
				if (err == nil) != e.Enabled {
					t.Errorf("%s: enabled=%v but ParseModels err=%v", e.Name, e.Enabled, err)
				}
			}
		})
	}
}
