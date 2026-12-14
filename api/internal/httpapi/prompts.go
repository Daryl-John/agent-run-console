package httpapi

import (
	"net/http"

	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
)

func (s *server) createPrompt(w http.ResponseWriter, r *http.Request) {
	var in prompts.Prompt
	if err := decode(w, r, &in); err != nil {
		writeErr(w, err)
		return
	}
	p, err := s.prompts.Create(in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *server) listPrompts(w http.ResponseWriter, _ *http.Request) {
	out, err := s.prompts.List()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getPrompt(w http.ResponseWriter, r *http.Request) {
	p, err := s.prompts.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) updatePrompt(w http.ResponseWriter, r *http.Request) {
	var in prompts.Prompt
	if err := decode(w, r, &in); err != nil {
		writeErr(w, err)
		return
	}
	p, err := s.prompts.Update(r.PathValue("id"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) deletePrompt(w http.ResponseWriter, r *http.Request) {
	if err := s.prompts.Delete(r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) listBatches(w http.ResponseWriter, r *http.Request) {
	out, err := s.prompts.ListBatches(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
