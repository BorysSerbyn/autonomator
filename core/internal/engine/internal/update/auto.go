package update

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

const (
	CheckEvery = time.Hour
	RetryAfter = 24 * time.Hour
)

type AutoState struct {
	CheckedAt    *time.Time `json:"checkedAt,omitempty"`
	CheckError   string     `json:"checkError,omitempty"`
	Latest       string     `json:"latest,omitempty"`
	Downloadable bool       `json:"downloadable,omitempty"`
	Tried        string     `json:"tried,omitempty"`
	TriedAt      *time.Time `json:"triedAt,omitempty"`
	Waiting      string     `json:"waiting,omitempty"`
}

func LoadAuto(path string) (AutoState, error) {
	var st AutoState
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(b, &st)
}

func changeAuto(path string, change func(*AutoState)) error {
	return atomicfile.UpdateJSON(path, func(p string) (*AutoState, error) {
		st, err := LoadAuto(p)
		return &st, err
	}, func(st *AutoState) error { change(st); return nil })
}

func RecordCheck(path, tag string, downloadable bool, checkErr error, now time.Time) error {
	return changeAuto(path, func(st *AutoState) {
		st.CheckedAt, st.CheckError = &now, ""
		if checkErr != nil {
			st.CheckError = checkErr.Error()
			return
		}
		st.Latest, st.Downloadable = tag, downloadable
	})
}

func RecordTry(path, tag string, now time.Time) error {
	return changeAuto(path, func(st *AutoState) { st.Tried, st.TriedAt, st.Waiting = tag, &now, "" })
}

func RecordWaiting(path, waiting string) error {
	return changeAuto(path, func(st *AutoState) { st.Waiting = waiting })
}

type Facts struct {
	Now        time.Time
	Enabled    bool
	Current    string
	Blocked    string
	Installing bool
	Busy       string
	When       func(t, now time.Time) string
}

type AutoPlan struct {
	Check   bool
	Install string
	Waiting string
}

func Decide(st AutoState, f Facts) AutoPlan {
	var plan AutoPlan
	plan.Check = st.CheckedAt == nil || f.Now.Sub(*st.CheckedAt) >= CheckEvery || f.Now.Before(*st.CheckedAt)
	if !f.Enabled || f.Blocked != "" || f.Installing || !Newer(f.Current, st.Latest) {
		return plan
	}
	tag := st.Latest
	switch {
	case !st.Downloadable:
		plan.Waiting = tag + " has no download for this computer, so it isn't installed automatically"
	case st.Tried == tag && st.TriedAt != nil && f.Now.Sub(*st.TriedAt) < RetryAfter:
		plan.Waiting = "The automatic update to " + tag + " didn't finish; it's tried again after " + f.When(st.TriedAt.Add(RetryAfter), f.Now)
	case f.Busy != "":
		plan.Waiting = tag + " installs automatically once nothing is running (" + f.Busy + ")"
	default:
		plan.Install = tag
	}
	return plan
}
