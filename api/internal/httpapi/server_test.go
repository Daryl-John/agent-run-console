package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	h := New(runs.NewMemStore())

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
	h := New(runs.NewMemStore())
	if rec := do(t, h, "POST", "/api/runs", `{"task":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/api/runs/nope", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
}
