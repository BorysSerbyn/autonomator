package permissions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type Info struct {
	Name, Label string
	Means       string
}

var All = []Info{
	{"input-monitoring", "Input Monitoring", "reading the keyboard and mouse (a key-press stream); on Linux, reading /dev/input"},
	{"accessibility", "Accessibility", "controlling other apps and reading their windows"},
	{"screen-recording", "Screen Recording", "seeing the screen"},
	{"notifications", "Notifications", "showing desktop notifications"},
	{"full-disk-access", "Full Disk Access", "reading other apps' protected data (Mail, Messages, Safari)"},
	{"calendars", "Calendars", "reading or changing calendars"},
	{"contacts", "Contacts", "reading or changing contacts"},
	{"reminders", "Reminders", "reading or changing reminders"},
	{"microphone", "Microphone", "recording sound"},
	{"camera", "Camera", "using the camera"},
	{"automation", "Automation", "sending Apple Events to other apps (AppleScript)"},
}

func Names() []string {
	out := make([]string, len(All))
	for i, p := range All {
		out[i] = p.Name
	}
	return out
}

func Known(name string) bool {
	_, ok := find(name)
	return ok
}

func Label(name string) string {
	if p, ok := find(name); ok {
		return p.Label
	}
	return name
}

func find(name string) (Info, bool) {
	for _, p := range All {
		if p.Name == name {
			return p, true
		}
	}
	return Info{}, false
}

func Check(what string, list []string) ([]string, error) {
	for _, p := range list {
		if !Known(p) {
			return nil, fmt.Errorf("%s: unknown permission %q (one of: %s)", what, p, strings.Join(Names(), ", "))
		}
	}
	return Sorted(list), nil
}

func Index(name string) int {
	return slices.IndexFunc(All, func(i Info) bool { return i.Name == name })
}

func Sorted(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	out := slices.Clone(list)
	slices.Sort(out)
	return slices.Compact(out)
}

type Status string

const (
	Granted     Status = "granted"
	Missing     Status = "missing"
	Unknown     Status = "unknown"
	Unsupported Status = "unsupported"
	NotChecked  Status = "not-checked"
)

var Statuses = []Status{Granted, Missing, Unknown, Unsupported, NotChecked}

func (s Status) Blocks() bool { return s == Missing }

func (s Status) Shown() bool { return s != Unknown && s != Unsupported }

func (s Status) Text() string {
	switch s {
	case Granted:
		return "Allowed"
	case Missing:
		return "Not allowed"
	case Unknown:
		return "Can't be checked"
	case Unsupported:
		return "Not on this computer"
	}
	return "Not checked yet"
}

type State struct {
	CheckedAt   time.Time          `json:"checkedAt"`
	Permissions map[string]Status  `json:"permissions"`
	Requests    map[string]Request `json:"requests,omitempty"`
}

type Request struct {
	At    time.Time `json:"at"`
	Asked bool      `json:"asked"`
	Why   string    `json:"why,omitempty"`
}

func (s *State) Of(name string) Status {
	if s == nil {
		return NotChecked
	}
	if st, ok := s.Permissions[name]; ok && st != "" {
		return st
	}
	return NotChecked
}

func Load(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &s, nil
}

func Update(path string, change func(*State)) error {
	return atomicfile.UpdateJSON(path, func(path string) (*State, error) {
		s, _ := Load(path)
		if s == nil {
			s = &State{}
		}
		return s, nil
	}, func(s *State) error {
		change(s)
		return nil
	})
}
