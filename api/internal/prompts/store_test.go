package prompts

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMemStore(t *testing.T) {
	promptStoreSuite(t, func(t *testing.T) PromptStore { return NewMemStore() })
}

func promptStoreSuite(t *testing.T, newStore func(t *testing.T) PromptStore) {
	t.Run("Create", func(t *testing.T) {
		s := newStore(t)
		in := Prompt{ID: "x", Name: "  n ", Task: " t ", CreatedAt: time.Unix(1, 0)}
		p, err := s.Create(in)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.ID) != 36 || p.ID == "x" || p.Name != "n" || p.Task != "t" {
			t.Fatalf("unexpected prompt %+v", p)
		}
		if !p.CreatedAt.Equal(p.UpdatedAt) || p.CreatedAt.Year() < 2020 || p.CreatedAt.Location() != time.UTC {
			t.Fatalf("bad timestamps %+v", p)
		}
		for _, bad := range []Prompt{
			{Name: "", Task: "t"}, {Name: " \t", Task: "t"},
			{Name: "n", Task: ""}, {Name: "n", Task: "  "},
			{Name: strings.Repeat("a", 201), Task: "t"},
		} {
			if _, err := s.Create(bad); !errors.Is(err, ErrInvalid) {
				t.Errorf("Create(%+v) err = %v, want ErrInvalid", bad, err)
			}
		}
		if _, err := s.Create(Prompt{Name: strings.Repeat("é", 200), Task: "t"}); err != nil {
			t.Errorf("200-rune name: %v", err)
		}
	})
	t.Run("Get", func(t *testing.T) {
		s := newStore(t)
		p, _ := s.Create(Prompt{Name: "n", Task: "t"})
		got, err := s.Get(p.ID)
		if err != nil || got.ID != p.ID || got.Name != "n" {
			t.Fatalf("got %+v, %v", got, err)
		}
		for _, id := range []string{"00000000-0000-4000-8000-000000000000", "nope", ""} {
			if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
				t.Errorf("Get(%q) err = %v, want ErrNotFound", id, err)
			}
		}
	})
	t.Run("List", func(t *testing.T) {
		s := newStore(t)
		got, err := s.List()
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty list = %#v, %v", got, err)
		}
		a, _ := s.Create(Prompt{Name: "a", Task: "t"})
		time.Sleep(2 * time.Millisecond)
		b, _ := s.Create(Prompt{Name: "b", Task: "t"})
		got, _ = s.List()
		if len(got) != 2 || got[0].ID != b.ID || got[1].ID != a.ID {
			t.Fatalf("want newest first, got %+v", got)
		}
	})
	t.Run("Update", func(t *testing.T) {
		s := newStore(t)
		p, _ := s.Create(Prompt{Name: "n", Task: "t"})
		time.Sleep(2 * time.Millisecond)
		u, err := s.Update(p.ID, Prompt{ID: "other", Name: " n2 ", Task: "t2"})
		if err != nil {
			t.Fatal(err)
		}
		if u.ID != p.ID || u.Name != "n2" || u.Task != "t2" || !u.CreatedAt.Equal(p.CreatedAt) || !u.UpdatedAt.After(p.UpdatedAt) {
			t.Fatalf("unexpected update %+v (was %+v)", u, p)
		}
		if got, _ := s.Get(p.ID); got != u {
			t.Fatalf("not persisted: %+v", got)
		}
		if _, err := s.Update(p.ID, Prompt{Name: " ", Task: "t"}); !errors.Is(err, ErrInvalid) {
			t.Errorf("err = %v, want ErrInvalid", err)
		}
		if _, err := s.Update("nope", Prompt{Name: "n", Task: "t"}); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
	t.Run("Delete", func(t *testing.T) {
		s := newStore(t)
		p, _ := s.Create(Prompt{Name: "n", Task: "t"})
		other, _ := s.Create(Prompt{Name: "o", Task: "t"})
		_, _ = s.CreateBatch(p.ID, nil)
		_, _ = s.CreateBatch(other.ID, nil)
		if err := s.Delete(p.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get(p.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get after delete: %v", err)
		}
		if _, err := s.ListBatches(p.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("ListBatches after delete: %v", err)
		}
		if bs, _ := s.ListBatches(other.ID); len(bs) != 1 {
			t.Errorf("other prompt's batches = %+v", bs)
		}
		if err := s.Delete(p.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("second Delete: %v", err)
		}
		if err := s.Delete("nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("Delete(nope): %v", err)
		}
	})
	t.Run("CreateBatch", func(t *testing.T) {
		s := newStore(t)
		p, _ := s.Create(Prompt{Name: "n", Task: "t"})
		ids := []string{"r1", "r2"}
		b, err := s.CreateBatch(p.ID, ids)
		if err != nil {
			t.Fatal(err)
		}
		ids[0] = "changed"
		if got, _ := s.ListBatches(p.ID); len(got) != 1 || !reflect.DeepEqual(got[0].RunIDs, []string{"r1", "r2"}) {
			t.Errorf("run ids = %+v, want a copy of [r1 r2]", got)
		}
		if nb, _ := s.CreateBatch(p.ID, nil); nb.RunIDs == nil {
			t.Error("RunIDs must be an empty array, not nil")
		}
		if len(b.ID) != 36 || b.PromptID != p.ID || b.CreatedAt.IsZero() || b.CreatedAt.Location() != time.UTC {
			t.Fatalf("unexpected batch %+v", b)
		}
		if _, err := s.CreateBatch("nope", nil); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
	t.Run("ListBatches", func(t *testing.T) {
		s := newStore(t)
		p, _ := s.Create(Prompt{Name: "n", Task: "t"})
		got, err := s.ListBatches(p.ID)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty list = %#v, %v", got, err)
		}
		b1, _ := s.CreateBatch(p.ID, nil)
		time.Sleep(2 * time.Millisecond)
		b2, _ := s.CreateBatch(p.ID, nil)
		got, _ = s.ListBatches(p.ID)
		if len(got) != 2 || got[0].ID != b2.ID || got[1].ID != b1.ID {
			t.Fatalf("want newest first, got %+v", got)
		}
		if _, err := s.ListBatches("nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestMemStoreConcurrent(t *testing.T) {
	s := NewMemStore()
	p, _ := s.Create(Prompt{Name: "n", Task: "t"})
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Create(Prompt{Name: "n", Task: "t"}); err != nil {
				t.Error(err)
			}
			if _, err := s.CreateBatch(p.ID, nil); err != nil {
				t.Error(err)
			}
			_, _ = s.List()
			_, _ = s.ListBatches(p.ID)
		}()
	}
	wg.Wait()
	if got, _ := s.List(); len(got) != 51 {
		t.Fatalf("prompts = %d", len(got))
	}
	if got, _ := s.ListBatches(p.ID); len(got) != 50 {
		t.Fatalf("batches = %d", len(got))
	}
}
