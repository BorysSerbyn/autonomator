package update

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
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
	WaitingSays  said.Text  `json:"waitingSays,omitzero"`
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
	return changeAuto(path, func(st *AutoState) { st.Tried, st.TriedAt, st.Waiting, st.WaitingSays = tag, &now, "", said.Text{} })
}

func RecordWaiting(path string, waiting said.Text) error {
	return changeAuto(path, func(st *AutoState) { st.Waiting, st.WaitingSays = "", waiting })
}

type Facts struct {
	Now        time.Time
	Enabled    bool
	Current    string
	Blocked    string
	Installing bool
	Busy       said.Text
}

type AutoPlan struct {
	Check   bool
	Install string
	Waiting said.Text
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
		plan.Waiting = said.So("waiting-no-download", tag)
	case st.Tried == tag && st.TriedAt != nil && f.Now.Sub(*st.TriedAt) < RetryAfter:
		plan.Waiting = said.So("waiting-retry", tag, st.TriedAt.Add(RetryAfter).Format(time.RFC3339))
	case !f.Busy.IsZero():
		plan.Waiting = said.So("waiting-busy", tag).With(f.Busy)
	default:
		plan.Install = tag
	}
	return plan
}
