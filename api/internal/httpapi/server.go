// Package httpapi exposes the runs store over HTTP and Server-Sent Events.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

// New returns the API's HTTP handler.
func New(store runs.Store) http.Handler {
	s := &server{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/runs", s.listRuns)
	mux.HandleFunc("POST /api/runs", s.createRun)
	mux.HandleFunc("GET /api/runs/{id}", s.getRun)
	mux.HandleFunc("POST /api/runs/{id}/events", s.appendStep)
	mux.HandleFunc("POST /api/runs/{id}/finish", s.finishRun)
	mux.HandleFunc("GET /api/runs/{id}/stream", s.stream)
	return mux
}

type server struct{ store runs.Store }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, runs.ErrNotFound) {
		code = http.StatusNotFound
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(v)
}

func (s *server) listRuns(w http.ResponseWriter, r *http.Request) {
	out, err := s.store.List(r.URL.Query().Get("source"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createRun(w http.ResponseWriter, r *http.Request) {
	var in runs.Run
	if err := decode(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	run, err := s.store.Create(in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (s *server) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *server) appendStep(w http.ResponseWriter, r *http.Request) {
	var in runs.Step
	if err := decode(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	step, err := s.store.AppendStep(r.PathValue("id"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, step)
}

func (s *server) finishRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status     string `json:"status"`
		EvalResult string `json:"eval_result"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	run, err := s.store.Finish(r.PathValue("id"), in.Status, in.EvalResult)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// stream sends existing steps, then each new step, as Server-Sent Events.
func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, cancel := s.store.Subscribe(id)
	defer cancel()
	run, err := s.store.Get(id)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	send := func(st runs.Step) {
		b, _ := json.Marshal(st)
		fmt.Fprintf(w, "event: step\ndata: %s\n\n", b)
		flusher.Flush()
	}
	last := 0
	for _, st := range run.Steps {
		send(st)
		last = st.Seq
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case st := <-ch:
			if st.Seq > last {
				send(st)
				last = st.Seq
			}
		}
	}
}
