package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type formerlyLogged struct {
	path   string
	Event  string    `json:"event"`
	At     time.Time `json:"at"`
	Cursor string    `json:"cursor"`
	Waits  struct {
		occurrence.Observed
		For []string `json:"heardBy"`
	} `json:"handsOn"`
}

func (was formerlyLogged) said() any {
	type event struct {
		ID   string    `json:"id"`
		Type string    `json:"type,omitempty"`
		At   time.Time `json:"at,omitzero"`
		To   string    `json:"to,omitempty"`
	}
	ev := was.Waits.Observed
	return struct {
		At     time.Time `json:"at"`
		Events []event   `json:"events"`
		Cursor string    `json:"cursor,omitempty"`
	}{was.At, []event{{was.Event, ev.Type, ev.At, ev.To}}, was.Cursor}
}

func streamLogsSayWhatCame(a *App, _ secrets.Store) error {
	l := a.Layout
	logs, err := os.ReadDir(l.StreamLog(""))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	errs := []error{leftAsIs(err)}
	waits := map[string][]occurrence.Observed{}
	var former []formerlyLogged
	for _, log := range logs {
		files, _ := filepath.Glob(filepath.Join(l.StreamLog(log.Name()), "*.json"))
		for _, path := range files {
			was := formerlyLogged{path: path}
			raw, err := os.ReadFile(path)
			if err == nil {
				err = json.Unmarshal(raw, &was)
			}
			if err != nil {
				logf("%s can't be read: %v", path, err)
			}
			if err != nil || was.Event == "" {
				continue
			}
			former = append(former, was)
			for _, name := range was.Waits.For {
				ev := was.Waits.Observed
				ev.Stream, ev.Heard = log.Name(), was.At
				waits[name] = append(waits[name], ev)
			}
		}
	}
	if a.graph != nil && len(former) > 0 {
		return leftAsIs(errWaitsForStart)
	}
	for name, evs := range waits {
		if err := l.arentRun(name, evs); err != nil {
			return errors.Join(append(errs, leftAsIs(fmt.Errorf("what %s still has to run: %w", name, err)))...)
		}
	}
	for _, was := range former {
		errs = append(errs, leftAsIs(atomicfile.WriteJSON(was.path, was.said())))
	}
	return errors.Join(errs...)
}

func (l Layout) arentRun(name string, evs []occurrence.Observed) error {
	if !exists(Hooks.file(l, name)) {
		return nil
	}
	runs, err := history.Runs(l.History(), name, archive.Keep[history.Entry]{})
	if err != nil {
		logf("%s: its runs can't all be read: %v", name, err)
	}
	since, has := time.Now(), map[string]bool{}
	for _, ev := range evs {
		since = occurrence.Earlier(since, ev.Heard)
	}
	err = runs.Since(since, func(e *history.Entry) {
		for _, ev := range evs {
			has[ev.Key()] = has[ev.Key()] || e.IsFor(ev)
		}
	})
	if err != nil {
		logf("%s: its runs can't all be read, for what it still has to run: %v", name, err)
	}
	stands := l.eachOfItsRunsCounts(name)
	for _, ev := range evs {
		if has[ev.Key()] {
			continue
		}
		if err := isNotRun(runs, stands, occurrence.Of(name, occurrence.OnEvent, ev), stoppedWaiting(nil, cutByTheStop)); err != nil {
			return err
		}
	}
	return nil
}

func isNotRun(runs *archive.Archive[history.Entry], stands bool, why occurrence.Actual, run runstatus.Run) error {
	_, err := runs.Append(history.Entry{Run: forOccurrence(run, why), Events: why.Observed(), StandsAlone: stands})
	return err
}
