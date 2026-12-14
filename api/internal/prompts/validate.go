package prompts

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const maxNameLen = 200

// validate trims p's name and task and checks them.
func validate(p Prompt) (Prompt, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.Task = strings.TrimSpace(p.Task)
	if p.Name == "" || p.Task == "" {
		return Prompt{}, fmt.Errorf("%w: name and task are required", ErrInvalid)
	}
	if utf8.RuneCountInString(p.Name) > maxNameLen {
		return Prompt{}, fmt.Errorf("%w: name must be at most %d characters", ErrInvalid, maxNameLen)
	}
	return p, nil
}
