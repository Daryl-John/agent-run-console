package httpapi

import (
	"crypto/subtle"
	"fmt"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/Daryl-John/agent-run-console/api/internal/launch"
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

// isLocalHost reports whether the Host header is localhost, 127.0.0.1 or
// [::1], optionally followed by a numeric port, compared case-insensitively.
// It guards against DNS rebinding and ignores X-Forwarded-Host, Forwarded and
// X-Forwarded-For on purpose.
func isLocalHost(r *http.Request) bool {
	h := strings.ToLower(r.Host)
	for _, name := range []string{"localhost", "127.0.0.1", "[::1]"} {
		if h == name {
			return true
		}
		if port, ok := strings.CutPrefix(h, name+":"); ok && port != "" {
			for _, c := range port {
				if c < '0' || c > '9' {
					return false
				}
			}
			return true
		}
	}
	return false
}

// denyLaunch answers 403 with one fixed message for a missing or wrong token.
func denyLaunch(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "launch requires a valid launch token"})
}

// launchRun starts one run per model for a prompt. It is loopback-only and
// requires a JSON content type. See docs/architecture.md, "Launch endpoint security".
func (s *server) launchRun(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "launch is only available from the local machine"})
		return
	}
	if !isLocalHost(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "launch requires a localhost Host header"})
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type must be application/json"})
		return
	}
	got := r.Header.Get("X-Launch-Token")
	tokenOK := s.launcher.LaunchToken != "" &&
		subtle.ConstantTimeCompare([]byte(got), []byte(s.launcher.LaunchToken)) == 1
	if s.launcher.LaunchTokenConfigured && !tokenOK {
		denyLaunch(w)
		return
	}
	var in struct {
		PromptID string   `json:"prompt_id"`
		Task     string   `json:"task"`
		Models   []string `json:"models"`
		Sandbox  string   `json:"sandbox"`
	}
	if err := decode(w, r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if (in.PromptID == "") == (in.Task == "") {
		writeErr(w, fmt.Errorf("%w: exactly one of prompt_id or task is required", runs.ErrInvalid))
		return
	}
	sandbox, err := launch.ParseSandbox(in.Sandbox)
	if err != nil {
		writeErr(w, err)
		return
	}
	models, err := s.launcher.ParseModels(in.Models)
	if err != nil {
		writeErr(w, err)
		return
	}
	for i := range models {
		if models[i].Provider == "codex" {
			models[i].Sandbox = sandbox
		}
	}
	if !tokenOK {
		for _, m := range models {
			if m.NeedsToken() {
				denyLaunch(w)
				return
			}
		}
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
		source := "console"
		if m.Provider == "codex" {
			source = "codex"
		}
		run, err := s.store.Create(runs.Run{Task: prompt.Task, Source: source, Model: m.Name})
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
