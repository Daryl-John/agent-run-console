package launch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func TestCodexEnv(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"empty", nil, []string{}},
		{"safe only", []string{"PATH=/bin", "HOME=/h", "FOO=bar"}, []string{"PATH=/bin", "HOME=/h", "FOO=bar"}},
		{
			"strips secrets",
			[]string{"PATH=/bin", "CONSOLE_LAUNCH_TOKEN=t", "OPENAI_API_KEY=sk", "HOME=/h", "CODEX_ACCESS_TOKEN=a", "CODEX_API_KEY=c", "OPENROUTER_API_KEY=r", "FOO=bar"},
			[]string{"PATH=/bin", "HOME=/h", "FOO=bar"},
		},
		{
			"keeps lookalikes",
			[]string{"OPENAI_API_KEY_OLD=x", "OPENROUTER_API_KEY=r", "OPENAI_API_KEY=sk", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"},
			[]string{"OPENAI_API_KEY_OLD=x", "OPENROUTER_API_KEY_OLD=o", "MY_OPENROUTER_API_KEY=m"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := codexEnv(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("codexEnv(%v) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestCodexChildEnv(t *testing.T) {
	script, err := filepath.Abs("testdata/fake_codex.py")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	t.Setenv("FAKE_CODEX_OUT", out)
	t.Setenv("CONSOLE_LAUNCH_TOKEN", "secret")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("CODEX_ACCESS_TOKEN", "tok-test")
	t.Setenv("CODEX_API_KEY", "ck-test")
	t.Setenv("OPENROUTER_API_KEY", "or-test")
	t.Setenv("HOME", "/tmp/fake-home")
	path := os.Getenv("PATH")

	store := runs.NewMemStore()
	l := New(store)
	l.CodexEnabled = true
	l.CodexBin = script
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		l.Shutdown(ctx)
	})
	if err := l.Reserve(1); err != nil {
		t.Fatal(err)
	}
	run, _ := store.Create(runs.Run{Task: "t", Source: "console", Model: "codex"})
	l.Start(run.ID, Model{Name: "codex", Provider: "codex", Arg: "codex", Sandbox: "read-only"}, "t")

	var seen map[string]any
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, _ := os.ReadFile(out)
		if len(b) > 0 && json.Unmarshal(b, &seen) == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fake codex never ran")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, k := range []string{"CONSOLE_LAUNCH_TOKEN", "OPENAI_API_KEY", "CODEX_ACCESS_TOKEN", "CODEX_API_KEY", "OPENROUTER_API_KEY"} {
		if seen[k] != false {
			t.Errorf("%s was passed to the codex child", k)
		}
	}
	// Version managers such as pyenv prepend to PATH, so only check it contains ours.
	if p, _ := seen["PATH"].(string); !strings.Contains(p, path) {
		t.Errorf("PATH = %q, want it to contain %q", p, path)
	}
	if seen["HOME"] != "/tmp/fake-home" {
		t.Errorf("HOME = %v", seen["HOME"])
	}
}
