// Package httpapi exposes the runs store over HTTP and Server-Sent Events.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/Daryl-John/agent-run-console/api/internal/launch"
	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

// New returns the API's HTTP handler.
func New(store runs.Store, ps prompts.PromptStore, l *launch.Launcher) http.Handler {
	s := &server{store: store, prompts: ps, launcher: l}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/runs", s.listRuns)
	mux.HandleFunc("POST /api/runs", s.createRun)
	mux.HandleFunc("GET /api/runs/{id}", s.getRun)
	mux.HandleFunc("POST /api/runs/{id}/events", s.appendStep)
	mux.HandleFunc("POST /api/runs/{id}/finish", s.finishRun)
	mux.HandleFunc("GET /api/runs/{id}/stream", s.stream)
	mux.HandleFunc("POST /api/prompts", s.createPrompt)
	mux.HandleFunc("GET /api/prompts", s.listPrompts)
	mux.HandleFunc("GET /api/prompts/{id}", s.getPrompt)
	mux.HandleFunc("PUT /api/prompts/{id}", s.updatePrompt)
	mux.HandleFunc("DELETE /api/prompts/{id}", s.deletePrompt)
	mux.HandleFunc("GET /api/prompts/{id}/batches", s.listBatches)
	mux.HandleFunc("POST /api/launch", s.launchRun)
	mux.HandleFunc("GET /api/models", s.listModels)
	return mux
}

type server struct {
	store    runs.Store
	prompts  prompts.PromptStore
	launcher *launch.Launcher
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		code = http.StatusRequestEntityTooLarge
	case errors.Is(err, runs.ErrNotFound), errors.Is(err, prompts.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, runs.ErrAlreadyFinished):
		code = http.StatusConflict
	case errors.Is(err, launch.ErrBusy):
		code = http.StatusTooManyRequests
	case errors.Is(err, runs.ErrInvalid), errors.Is(err, prompts.ErrInvalid), errors.Is(err, launch.ErrInvalid):
		code = http.StatusBadRequest
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// decode reads a JSON body of at most 1 MiB. Errors other than an oversized
// body wrap runs.ErrInvalid so writeErr maps them to 400.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return fmt.Errorf("%w: %v", runs.ErrInvalid, err)
	}
	return nil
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
	if err := decode(w, r, &in); err != nil {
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
	if err := decode(w, r, &in); err != nil {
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
	if err := decode(w, r, &in); err != nil {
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
	// The server-wide ReadTimeout would otherwise cancel the request context and end the stream.
	if err := http.NewResponseController(w).SetReadDeadline(time.Time{}); err != nil {
		log.Printf("stream: clear read deadline: %v", err)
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
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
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

// listModels returns the launchable models. It needs no token and holds only
// names, providers and an enabled flag.
func (s *server) listModels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.launcher.Models())
}
