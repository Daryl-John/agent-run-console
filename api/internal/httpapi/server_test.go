package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRunLifecycle(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)

	rec := do(t, h, "POST", "/api/runs", `{"task":"Triage support ticket","model":"mock"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: got %d %s", rec.Code, rec.Body)
	}
	var run runs.Run
	_ = json.Unmarshal(rec.Body.Bytes(), &run)

	rec = do(t, h, "POST", "/api/runs/"+run.ID+"/events", `{"kind":"tool","name":"search_tickets","latency_ms":800}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("append: got %d %s", rec.Code, rec.Body)
	}

	rec = do(t, h, "POST", "/api/runs/"+run.ID+"/finish", `{"status":"passed","eval_result":"pass"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("finish: got %d %s", rec.Code, rec.Body)
	}

	rec = do(t, h, "GET", "/api/runs/"+run.ID, "")
	var got runs.Run
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Status != "passed" || len(got.Steps) != 1 || got.Steps[0].Seq != 1 {
		t.Fatalf("unexpected run: %+v", got)
	}
}

func TestValidation(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)
	if rec := do(t, h, "POST", "/api/runs", `{"task":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/api/runs/nope", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
}

func newRunID(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := do(t, h, "POST", "/api/runs", `{"task":"t","model":"m"}`)
	var run runs.Run
	_ = json.Unmarshal(rec.Body.Bytes(), &run)
	return run.ID
}

func TestStatusCodes(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)
	id := newRunID(t, h)
	finished := newRunID(t, h)
	do(t, h, "POST", "/api/runs/"+finished+"/finish", `{"status":"passed"}`)
	big := `{"task":"` + strings.Repeat("a", 2<<20) + `","model":"m"}`

	cases := []struct {
		name, method, path, body string
		want                     int
		contains                 string
	}{
		{"bad source", "POST", "/api/runs", `{"task":"t","model":"m","source":"bogus"}`, 400, "source must be one of console, claude_code, codex"},
		{"omitted source", "POST", "/api/runs", `{"task":"t","model":"m"}`, 201, `"source":"console"`},
		{"codex source", "POST", "/api/runs", `{"task":"t","model":"m","source":"codex"}`, 201, ""},
		{"empty name", "POST", "/api/runs/" + id + "/events", `{"kind":"tool","name":""}`, 400, "name"},
		{"blank name", "POST", "/api/runs/" + id + "/events", `{"kind":"tool","name":"   "}`, 400, "name"},
		{"negative latency", "POST", "/api/runs/" + id + "/events", `{"kind":"tool","name":"x","latency_ms":-1}`, 400, "latency_ms"},
		{"valid step", "POST", "/api/runs/" + id + "/events", `{"kind":"tool","name":"x","latency_ms":0}`, 201, ""},
		{"finish lol", "POST", "/api/runs/" + id + "/finish", `{"status":"lol"}`, 400, "passed, failed, done"},
		{"finish empty", "POST", "/api/runs/" + id + "/finish", `{"status":""}`, 400, "status"},
		{"finish running", "POST", "/api/runs/" + id + "/finish", `{"status":"running"}`, 400, "status"},
		{"finish already finished", "POST", "/api/runs/" + finished + "/finish", `{"status":"failed"}`, 409, ""},
		{"finish missing run", "POST", "/api/runs/does-not-exist/finish", `{"status":"passed"}`, 404, ""},
		{"oversized body", "POST", "/api/runs", big, 413, ""},
		{"malformed json", "POST", "/api/runs", `{`, 400, ""},
		{"empty body", "POST", "/api/runs", ``, 400, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := do(t, h, c.method, c.path, c.body)
			if rec.Code != c.want {
				t.Fatalf("want %d, got %d %s", c.want, rec.Code, rec.Body)
			}
			if !strings.Contains(rec.Body.String(), c.contains) {
				t.Fatalf("body %q should contain %q", rec.Body, c.contains)
			}
		})
	}

	// Rejected finishes leave the run running.
	var got runs.Run
	_ = json.Unmarshal(do(t, h, "GET", "/api/runs/"+id, "").Body.Bytes(), &got)
	if got.Status != "running" {
		t.Fatalf("want running, got %s", got.Status)
	}
}

func TestSecondFinishKeepsRun(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)
	id := newRunID(t, h)
	if rec := do(t, h, "POST", "/api/runs/"+id+"/finish", `{"status":"passed"}`); rec.Code != 200 {
		t.Fatalf("first finish: %d", rec.Code)
	}
	var first runs.Run
	_ = json.Unmarshal(do(t, h, "GET", "/api/runs/"+id, "").Body.Bytes(), &first)
	if rec := do(t, h, "POST", "/api/runs/"+id+"/finish", `{"status":"failed"}`); rec.Code != 409 {
		t.Fatalf("second finish: want 409, got %d", rec.Code)
	}
	var second runs.Run
	_ = json.Unmarshal(do(t, h, "GET", "/api/runs/"+id, "").Body.Bytes(), &second)
	if second.Status != "passed" || first.EndedAt == nil || !second.EndedAt.Equal(*first.EndedAt) {
		t.Fatalf("run changed: %+v vs %+v", first, second)
	}
}

type errStore struct{ runs.Store }

func (errStore) Get(string) (runs.Run, error) { return runs.Run{}, errors.New("boom") }

func TestUnexpectedErrorIs500(t *testing.T) {
	h := New(errStore{runs.NewMemStore()}, prompts.NewMemStore(), nil)
	if rec := do(t, h, "GET", "/api/runs/x", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", rec.Code)
	}
}

func TestStreamSurvivesReadTimeout(t *testing.T) {
	store := runs.NewMemStore()
	ts := httptest.NewUnstartedServer(New(store, prompts.NewMemStore(), nil))
	ts.Config.ReadTimeout = 200 * time.Millisecond
	ts.Start()
	defer ts.Close()

	run, _ := store.Create(runs.Run{Task: "t", Model: "m"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/runs/"+run.ID+"/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	time.Sleep(500 * time.Millisecond)
	if _, err := store.AppendStep(run.ID, runs.Step{Kind: "tool", Name: "late"}); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if sc.Text() == "event: step" {
			return
		}
	}
	t.Fatalf("no step event received: %v", sc.Err())
}
func TestPromptLifecycle(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)

	rec := do(t, h, "POST", "/api/prompts", `{"name":"n","task":"t"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: got %d %s", rec.Code, rec.Body)
	}
	var p prompts.Prompt
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if len(p.ID) != 36 || p.Name != "n" {
		t.Fatalf("unexpected prompt %+v", p)
	}

	rec = do(t, h, "GET", "/api/prompts/"+p.ID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), p.ID) {
		t.Fatalf("get: got %d %s", rec.Code, rec.Body)
	}
	var list []prompts.Prompt
	rec = do(t, h, "GET", "/api/prompts", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if rec.Code != http.StatusOK || len(list) != 1 || list[0].ID != p.ID {
		t.Fatalf("list: got %d %s", rec.Code, rec.Body)
	}

	rec = do(t, h, "PUT", "/api/prompts/"+p.ID, `{"name":"n2","task":"t2"}`)
	var u prompts.Prompt
	_ = json.Unmarshal(rec.Body.Bytes(), &u)
	if rec.Code != http.StatusOK || u.Name != "n2" || u.Task != "t2" || u.ID != p.ID {
		t.Fatalf("update: got %d %s", rec.Code, rec.Body)
	}

	rec = do(t, h, "GET", "/api/prompts/"+p.ID+"/batches", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("batches: got %d %s", rec.Code, rec.Body)
	}

	rec = do(t, h, "DELETE", "/api/prompts/"+p.ID, "")
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete: got %d %q", rec.Code, rec.Body)
	}
	if rec = do(t, h, "GET", "/api/prompts/"+p.ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete: got %d", rec.Code)
	}
}

func TestPromptEmptyListIsArray(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)
	rec := do(t, h, "GET", "/api/prompts", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestPromptBatchesWithData(t *testing.T) {
	ps := prompts.NewMemStore()
	h := New(runs.NewMemStore(), ps, nil)
	p, _ := ps.Create(prompts.Prompt{Name: "n", Task: "t"})
	b, _ := ps.CreateBatch(p.ID, []string{"r1"})
	rec := do(t, h, "GET", "/api/prompts/"+p.ID+"/batches", "")
	var got []prompts.Batch
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || len(got) != 1 || got[0].ID != b.ID || got[0].PromptID != p.ID {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestPromptValidation(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)
	p, _ := json.Marshal(map[string]string{"name": strings.Repeat("a", 201), "task": "t"})
	for _, body := range []string{
		`{`, `{"name":"","task":"t"}`, `{"name":" ","task":"t"}`,
		`{"name":"n","task":""}`, `{"name":"n","task":"  "}`, string(p),
	} {
		if rec := do(t, h, "POST", "/api/prompts", body); rec.Code != http.StatusBadRequest {
			t.Errorf("POST %.30s: want 400, got %d", body, rec.Code)
		}
	}
	rec := do(t, h, "POST", "/api/prompts", `{"name":"n","task":"t"}`)
	var created prompts.Prompt
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if rec := do(t, h, "PUT", "/api/prompts/"+created.ID, `{"name":" ","task":"t"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("PUT: want 400, got %d", rec.Code)
	}
}

func TestPromptNotFound(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)
	for _, c := range [][2]string{
		{"GET", "/api/prompts/nope"},
		{"PUT", "/api/prompts/nope"},
		{"DELETE", "/api/prompts/nope"},
		{"GET", "/api/prompts/nope/batches"},
	} {
		if rec := do(t, h, c[0], c[1], `{"name":"n","task":"t"}`); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: want 404, got %d", c[0], c[1], rec.Code)
		}
	}
}

func TestPromptBodyTooLarge(t *testing.T) {
	h := New(runs.NewMemStore(), prompts.NewMemStore(), nil)
	body := `{"name":"n","task":"` + strings.Repeat("a", 1<<20) + `"}`
	if rec := do(t, h, "POST", "/api/prompts", body); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("want 413, got %d", rec.Code)
	}
}

type errPromptStore struct{ prompts.PromptStore }

func (errPromptStore) Get(string) (prompts.Prompt, error) {
	return prompts.Prompt{}, errors.New("boom")
}

func TestPromptUnexpectedErrorIs500(t *testing.T) {
	h := New(runs.NewMemStore(), errPromptStore{prompts.NewMemStore()}, nil)
	if rec := do(t, h, "GET", "/api/prompts/x", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", rec.Code)
	}
}
