package runs

import (
	"fmt"
	"strings"
)

// validateCreate checks r and fills in the default source.
func validateCreate(r Run) (Run, error) {
	if r.Task == "" || r.Model == "" {
		return Run{}, fmt.Errorf("%w: task and model are required", ErrInvalid)
	}
	if r.Source == "" {
		r.Source = "console"
	}
	switch r.Source {
	case "console", "claude_code", "codex":
	default:
		return Run{}, fmt.Errorf("%w: source must be one of console, claude_code, codex", ErrInvalid)
	}
	return r, nil
}

func validateStep(s Step) error {
	if s.Kind != "model" && s.Kind != "tool" {
		return fmt.Errorf(`%w: kind must be "model" or "tool"`, ErrInvalid)
	}
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if s.LatencyMS < 0 {
		return fmt.Errorf("%w: latency_ms must be >= 0", ErrInvalid)
	}
	return nil
}

func validateFinish(status string) error {
	if status != "passed" && status != "failed" && status != "done" {
		return fmt.Errorf("%w: status must be one of passed, failed, done", ErrInvalid)
	}
	return nil
}
