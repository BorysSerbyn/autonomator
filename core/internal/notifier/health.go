package notifier

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type Problem struct {
	What     string `json:"what"`
	Severity string `json:"severity" jsonschema:"error (it can't do its job) or attention (it can, but something needs looking at)"`
}

type Health struct {
	Problems []Problem `json:"problems" jsonschema:"what's wrong with it, worked out when asked; none when it's well"`
}

func (f *Folder) Health() Health {
	h := Health{Problems: []Problem{}}
	if err := f.writable(); err != nil {
		h.Problems = append(h.Problems, Problem{What: "its folder can't be written, so nothing can be sent: " + err.Error(), Severity: "error"})
	}
	_, unreadable, err := f.all()
	if err != nil {
		h.Problems = append(h.Problems, Problem{What: "its notices can't be listed: " + err.Error(), Severity: "error"})
	}
	switch len(unreadable) {
	case 0:
	case 1:
		h.Problems = append(h.Problems, Problem{What: "a notice can't be read: " + unreadable[0], Severity: "attention"})
	default:
		h.Problems = append(h.Problems, Problem{What: fmt.Sprintf("%d notices can't be read: %s", len(unreadable), strings.Join(unreadable, ", ")), Severity: "attention"})
	}
	return h
}

func (f *Folder) writable() error {
	if err := os.MkdirAll(f.notices(), 0o700); err != nil {
		return err
	}
	probe, err := os.CreateTemp(f.notices(), ".writable-*")
	if err != nil {
		return err
	}
	return errors.Join(probe.Close(), os.Remove(probe.Name()))
}
