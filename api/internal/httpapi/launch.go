package httpapi

import (
	"fmt"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/Daryl-John/agent-run-console/api/internal/prompts"
	"github.com/Daryl-John/agent-run-console/api/internal/runs"
)

// launchPromptNameRunes caps the name of a prompt saved from launch task text.
const launchPromptNameRunes = 60

// isLoopback reports whether the connection's peer is a loopback address.
// It ignores X-Forwarded-For and similar headers on purpose.
func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// launchRun starts one run per model for a prompt. It is loopback-only and
// requires a JSON content type. See docs/architecture.md, "Launch endpoint security".
func (s *server) launchRun(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "launch is only available from the local machine"})
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type must be application/json"})
		return
	}
	var in struct {
		PromptID string   `json:"prompt_id"`
		Task     string   `json:"task"`
		Models   []string `json:"models"`
	}
	if err := decode(w, r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if (in.PromptID == "") == (in.Task == "") {
		writeErr(w, fmt.Errorf("%w: exactly one of prompt_id or task is required", runs.ErrInvalid))
		return
	}
	models, err := s.launcher.ParseModels(in.Models)
	if err != nil {
		writeErr(w, err)
		return
	}
	var prompt prompts.Prompt
	if in.PromptID != "" {
		if prompt, err = s.prompts.Get(in.PromptID); err != nil {
			writeErr(w, err)
			return
		}
	}
	if err := s.launcher.Reserve(len(models)); err != nil {
		writeErr(w, err)
		return
	}
	started := false
	defer func() {
		if !started {
			s.launcher.Release(len(models))
		}
	}()

	if in.Task != "" {
		task := strings.TrimSpace(in.Task)
		name := strings.TrimSpace(strings.SplitN(task, "\n", 2)[0])
		if rs := []rune(name); len(rs) > launchPromptNameRunes {
			name = string(rs[:launchPromptNameRunes])
		}
		if prompt, err = s.prompts.Create(prompts.Prompt{Name: name, Task: in.Task}); err != nil {
			writeErr(w, err)
			return
		}
	}
	runIDs := make([]string, 0, len(models))
	for _, m := range models {
		run, err := s.store.Create(runs.Run{Task: prompt.Task, Source: "console", Model: m.Name})
		if err != nil {
			writeErr(w, err)
			return
		}
		runIDs = append(runIDs, run.ID)
	}
	batch, err := s.prompts.CreateBatch(prompt.ID, runIDs)
	if err != nil {
		writeErr(w, err)
		return
	}
	started = true
	for i, m := range models {
		s.launcher.Start(runIDs[i], m, prompt.Task)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"batch_id": batch.ID, "prompt_id": prompt.ID, "run_ids": runIDs})
}
