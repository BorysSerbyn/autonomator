package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func whatWaitedOnStreamsIsNotRun(a *App, _ secrets.Store) error {
	l := a.Layout
	files, _ := filepath.Glob(filepath.Join(l.StreamLog("*"), "*.json"))
	waits := map[string][]occurrence.Observed{}
	for _, path := range files {
		var was struct {
			At    time.Time `json:"at"`
			Waits struct {
				occurrence.Observed
				For     []string `json:"heardBy"`
				MoreMay bool     `json:"moreMayHear"`
			} `json:"handsOn"`
		}
		raw, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(raw, &was)
		}
		if err != nil {
			logf("%s can't be read: %v", path, err)
			continue
		}
		ev := was.Waits.Observed
		ev.Stream, ev.Heard = filepath.Base(filepath.Dir(path)), was.At
		for _, name := range was.Waits.For {
			waits[name] = append(waits[name], ev)
		}
		if was.Waits.MoreMay {
			for _, name := range l.whoListensTo(ev) {
				if !slices.Contains(was.Waits.For, name) {
					waits[name] = append(waits[name], ev)
				}
			}
		}
	}
	if a.graph != nil && len(waits) > 0 {
		return leftAsIs(errWaitsForStart)
	}
	var errs []error
	for name, evs := range waits {
		if err := l.arentRun(name, evs); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("what %s still has to run: %w", name, err)))
		}
	}
	return errors.Join(errs...)
}

func (l Layout) whoListensTo(ev occurrence.Observed) (names []string) {
	for _, key := range l.savedKeys() {
		name, is := strings.CutPrefix(key, automationKey)
		if !is || !l.wasOn(name) || !ev.Reaches(name) {
			continue
		}
		if d, err := l.parsed(name); err == nil && d.On != nil && d.On.Stream == ev.Stream && d.On.Matches(ev.Type) {
			names = append(names, name)
		}
	}
	return names
}

func (l Layout) wasOn(name string) bool {
	is, _ := atomicfile.ReadStates(l.StateOf(automationKey + name))
	paused, _ := atomicfile.Load[*pause](is, "paused")
	return paused == nil && l.trustedAs(name) != nil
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
