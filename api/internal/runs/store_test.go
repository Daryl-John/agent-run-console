package runs

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

func TestSubscribeCancelRemovesEntry(t *testing.T) {
	m := NewMemStore()
	_, cancel := m.Subscribe("r1")
	cancel()
	if _, ok := m.subs["r1"]; ok {
		t.Fatal("subs entry should be removed after last cancel")
	}
	cancel() // second call must not panic
}

func TestSlowSubscriberDropIsLogged(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	m := NewMemStore()
	run, err := m.Create(Run{Task: "t", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	_, cancel := m.Subscribe(run.ID)
	defer cancel()
	for i := 0; i < 70; i++ {
		if _, err := m.AppendStep(run.ID, Step{Kind: "tool", Name: "secret-name"}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := m.Get(run.ID)
	if len(got.Steps) != 70 {
		t.Fatalf("want 70 steps, got %d", len(got.Steps))
	}
	out := buf.String()
	if !strings.Contains(out, run.ID) {
		t.Fatalf("log should contain run id: %q", out)
	}
	if strings.Contains(out, "secret-name") {
		t.Fatalf("log must not contain step name: %q", out)
	}
}
