package runs

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMemStore(t *testing.T) {
	runStoreSuite(t, func(t *testing.T) Store { return NewMemStore() })
}

func TestFanoutCancelRemovesEntry(t *testing.T) {
	f := newFanout()
	_, cancel := f.subscribe("r1")
	cancel()
	if _, ok := f.subs["r1"]; ok {
		t.Fatal("subs entry should be removed after last cancel")
	}
	cancel() // second call must not panic
}

func mustCreate(t *testing.T, s Store, r Run) Run {
	t.Helper()
	got, err := s.Create(r)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func decoded(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// runStoreSuite is the behaviour every Store implementation must meet.
func runStoreSuite(t *testing.T, newStore func(t *testing.T) Store) {
	t.Run("CreateDefaults", func(t *testing.T) {
		s := newStore(t)
		before := time.Now().UTC().Add(-time.Second)
		r := mustCreate(t, s, Run{Task: "t", Model: "m", Steps: []Step{{Seq: 9, Kind: "tool", Name: "x"}}})
		if r.Source != "console" || r.Status != "running" || r.Steps != nil || r.EndedAt != nil {
			t.Fatalf("bad defaults: %+v", r)
		}
		if len(r.ID) != 36 || r.StartedAt.Before(before) || r.StartedAt.Location() != time.UTC {
			t.Fatalf("bad id or start time: %+v", r)
		}
		got, err := s.Get(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, r) {
			t.Fatalf("Create result differs from Get:\n create %+v\n get    %+v", r, got)
		}
	})

	t.Run("CreateValidation", func(t *testing.T) {
		s := newStore(t)
		for name, r := range map[string]Run{
			"no task":    {Model: "m"},
			"no model":   {Task: "t"},
			"bad source": {Task: "t", Model: "m", Source: "bogus"},
		} {
			if _, err := s.Create(r); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%s: want ErrInvalid, got %v", name, err)
			}
		}
		if _, err := s.Create(Run{Task: "t", Model: "m", Source: "codex"}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("OptionalFieldsRoundTrip", func(t *testing.T) {
		s := newStore(t)
		bare := mustCreate(t, s, Run{Task: "t", Model: "m"})
		full := mustCreate(t, s, Run{Task: "t", Model: "m", Repo: "r", Branch: "b"})
		got, _ := s.Get(bare.ID)
		if got.Repo != "" || got.Branch != "" || got.EvalResult != "" || got.EndedAt != nil {
			t.Fatalf("empty fields should read back empty: %+v", got)
		}
		got, _ = s.Get(full.ID)
		if got.Repo != "r" || got.Branch != "b" {
			t.Fatalf("repo/branch lost: %+v", got)
		}
	})

	t.Run("GetMissing", func(t *testing.T) {
		s := newStore(t)
		for _, id := range []string{"not-a-uuid", "", "00000000-0000-4000-8000-000000000000"} {
			if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
				t.Fatalf("Get(%q): want ErrNotFound, got %v", id, err)
			}
		}
	})

	t.Run("List", func(t *testing.T) {
		s := newStore(t)
		if got, err := s.List(""); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty list should be non-nil and empty: %v %v", got, err)
		}
		a := mustCreate(t, s, Run{Task: "a", Model: "m", Source: "codex"})
		time.Sleep(5 * time.Millisecond)
		b := mustCreate(t, s, Run{Task: "b", Model: "m"})
		if _, err := s.AppendStep(a.ID, Step{Kind: "tool", Name: "n"}); err != nil {
			t.Fatal(err)
		}
		all, err := s.List("")
		if err != nil || len(all) != 2 || all[0].ID != b.ID || all[1].ID != a.ID {
			t.Fatalf("want newest first [b a], got %+v (%v)", all, err)
		}
		for _, r := range all {
			if r.Steps != nil {
				t.Fatalf("List must omit steps: %+v", r)
			}
		}
		codex, _ := s.List("codex")
		if len(codex) != 1 || codex[0].ID != a.ID {
			t.Fatalf("source filter: %+v", codex)
		}
	})

	t.Run("AppendStep", func(t *testing.T) {
		s := newStore(t)
		r := mustCreate(t, s, Run{Task: "t", Model: "m"})
		for name, st := range map[string]Step{
			"bad kind":     {Kind: "x", Name: "n"},
			"blank name":   {Kind: "tool", Name: "  "},
			"neg latency":  {Kind: "tool", Name: "n", LatencyMS: -1},
			"empty kind":   {Name: "n"},
			"empty":        {},
			"model no nam": {Kind: "model"},
		} {
			if _, err := s.AppendStep(r.ID, st); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%s: want ErrInvalid, got %v", name, err)
			}
		}
		for _, id := range []string{"not-a-uuid", "00000000-0000-4000-8000-000000000000"} {
			if _, err := s.AppendStep(id, Step{Kind: "tool", Name: "n"}); !errors.Is(err, ErrNotFound) {
				t.Fatalf("AppendStep(%q): want ErrNotFound, got %v", id, err)
			}
		}
		for i := 1; i <= 3; i++ {
			st, err := s.AppendStep(r.ID, Step{Seq: 99, Kind: "tool", Name: "n"})
			if err != nil || st.Seq != i {
				t.Fatalf("want seq %d, got %+v (%v)", i, st, err)
			}
		}
	})

	t.Run("AppendStepConcurrent", func(t *testing.T) {
		s := newStore(t)
		r := mustCreate(t, s, Run{Task: "t", Model: "m"})
		const n = 12
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := s.AppendStep(r.ID, Step{Kind: "tool", Name: "n"}); err != nil {
					errs <- err
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
		got, _ := s.Get(r.ID)
		if len(got.Steps) != n {
			t.Fatalf("want %d steps, got %d", n, len(got.Steps))
		}
		for i, st := range got.Steps {
			if st.Seq != i+1 {
				t.Fatalf("seqs must be 1..%d in order, got %+v", n, got.Steps)
			}
		}
	})

	t.Run("StepRoundTrip", func(t *testing.T) {
		s := newStore(t)
		r := mustCreate(t, s, Run{Task: "t", Model: "m"})
		in := json.RawMessage(`{"a": [1, 2, {"b": null}], "c": "d"}`)
		out := json.RawMessage(`"text"`)
		if _, err := s.AppendStep(r.ID, Step{Kind: "model", Name: "n", Input: in, Output: out, LatencyMS: 7, TokensIn: 3, TokensOut: 4, Error: "boom"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AppendStep(r.ID, Step{Kind: "tool", Name: "bare"}); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(r.ID)
		a, b := got.Steps[0], got.Steps[1]
		if !reflect.DeepEqual(decoded(t, a.Input), decoded(t, in)) || !reflect.DeepEqual(decoded(t, a.Output), decoded(t, out)) {
			t.Fatalf("input/output changed: %s %s", a.Input, a.Output)
		}
		if a.LatencyMS != 7 || a.TokensIn != 3 || a.TokensOut != 4 || a.Error != "boom" || a.Kind != "model" || a.Name != "n" {
			t.Fatalf("scalar fields lost: %+v", a)
		}
		if len(b.Input) != 0 || len(b.Output) != 0 || b.Error != "" {
			t.Fatalf("empty optional fields should read back empty: %+v", b)
		}
	})

	t.Run("Finish", func(t *testing.T) {
		s := newStore(t)
		r := mustCreate(t, s, Run{Task: "t", Model: "m"})
		if _, err := s.Finish(r.ID, "bogus", ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad status: want ErrInvalid, got %v", err)
		}
		if _, err := s.Finish("00000000-0000-4000-8000-000000000000", "done", ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("missing: want ErrNotFound, got %v", err)
		}
		if _, err := s.Finish("not-a-uuid", "done", ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("non-uuid: want ErrNotFound, got %v", err)
		}
		fin, err := s.Finish(r.ID, "passed", "all good")
		if err != nil {
			t.Fatal(err)
		}
		if fin.Status != "passed" || fin.EvalResult != "all good" || fin.EndedAt == nil || fin.EndedAt.Location() != time.UTC {
			t.Fatalf("bad finished run: %+v", fin)
		}
		got, _ := s.Get(r.ID)
		if !reflect.DeepEqual(got, fin) {
			t.Fatalf("Finish result differs from Get:\n finish %+v\n get    %+v", fin, got)
		}
		if _, err := s.Finish(r.ID, "failed", ""); !errors.Is(err, ErrAlreadyFinished) {
			t.Fatalf("second finish: want ErrAlreadyFinished, got %v", err)
		}
		r2 := mustCreate(t, s, Run{Task: "t", Model: "m"})
		fin2, _ := s.Finish(r2.ID, "done", "")
		if fin2.EvalResult != "" {
			t.Fatalf("empty eval_result should read back empty: %+v", fin2)
		}
	})

	t.Run("Subscribe", func(t *testing.T) {
		s := newStore(t)
		r := mustCreate(t, s, Run{Task: "t", Model: "m"})
		ch, cancel := s.Subscribe(r.ID)
		defer cancel()
		for i := 1; i <= 3; i++ {
			if _, err := s.AppendStep(r.ID, Step{Kind: "tool", Name: "n"}); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 3; i++ {
			select {
			case st := <-ch:
				if st.Seq != i {
					t.Fatalf("want seq %d, got %d", i, st.Seq)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for seq %d", i)
			}
		}
	})

	t.Run("SlowSubscriberDropIsLogged", func(t *testing.T) {
		s := newStore(t)
		var buf bytes.Buffer
		log.SetOutput(&buf)
		defer log.SetOutput(os.Stderr)

		run := mustCreate(t, s, Run{Task: "t", Model: "m"})
		_, cancel := s.Subscribe(run.ID)
		defer cancel()
		for i := 0; i < 70; i++ {
			if _, err := s.AppendStep(run.ID, Step{Kind: "tool", Name: "secret-name"}); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := s.Get(run.ID)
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
	})
}
