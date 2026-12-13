package engine

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type hookStore struct {
	place
	storeWords
}

var (
	Clocked = newHookStore(clockWords)
	Hooks   = newHookStore(hookWords)
)

func newHookStore(w storeWords) *hookStore {
	return &hookStore{place: place{name: w.storeName, noun: w.storeNoun, descFiles: w.descFiles, dir: func(l Layout) string { return l.in(w.folder) }}, storeWords: w}
}

func (s *hookStore) Files(l Layout) hooks.Store { return s.files(l) }

func (s *hookStore) Exists(l Layout, name string) bool { return s.Files(l).Exists(name) }

func (s *hookStore) hash(l Layout, name string) (string, error) {
	if path := s.Files(l).Path(name); filepath.Ext(path) == prompts.Ext {
		return templates.FileHash(path)
	}
	return dirHash(filepath.Join(s.Files(l).Programs(), name))
}

func (s *hookStore) load(l Layout) ([]Installation, []Broken, error) {
	partials, err := hooks.Partials(l.Clocked())
	if err != nil {
		return nil, nil, err
	}
	set, err := s.Files(l).Load()
	return folderLoad(set, err, func(r hooks.Hook) Installation { return hookOf(r, s, partials) })
}

func (s *hookStore) add(a *App, name, from string, replace bool) (string, error) {
	r, _, err := a.AddIn(context.Background(), s, name, from, replace)
	return r.Path, err
}

func (s *hookStore) remove(l Layout, name string) (string, error) { return s.Files(l).Delete(name) }

func (s *hookStore) data(l Layout, name string) string { return l.in(s.dataDir, name) }

func (s *hookStore) secretPrefix() string { return s.secret }

func (s *hookStore) forget(a *App, name string) error { return a.Memories().Forget(name) }

func (s *hookStore) deleted(l Layout, name, path string) string {
	return fmt.Sprintf("Deleted the %s %s (%s) and its settings (its data folder %s is kept).", s.noun, name, path, s.data(l, name))
}

func (s *hookStore) installed(id, name, path string) string {
	return fmt.Sprintf("Installed %s as the %s %q (%s), paused and not trusted.\n"+
		"Turn it on (trust it, and what it depends on): "+product.Command+" %s trust %s --resume", id, s.noun, name, path, s.name, name)
}

func (s *hookStore) installFix(name string) string {
	return product.Command + " " + s.name + " add " + name + " --from <folder>/" + s.programFile
}

func (s *hookStore) Read(t *templates.Template, path, text string) error {
	r, err := hooks.Parse(t.Name, path, text)
	if err != nil {
		return err
	}
	if err := hooks.RequireOutcome(r); err != nil {
		return err
	}
	if err := s.Files(Layout{}).Fits(r); err != nil {
		return err
	}
	t.Describe(r.Description)
	t.Model = r.Prompt != nil
	if r.On != nil {
		t.On = r.On.Type
		t.Brings(Streams.Noun(), r.On.Stream)
	}
	if r.Program != nil {
		t.Executables = []string{programs.ExecutableBeside(path, text)}
		t.Brings(Apps.Noun(), templates.AppNames(*r.Program)...)
	}
	return nil
}

func (s *hookStore) missing(a *App, name string, have []string) error {
	for _, other := range stores {
		if other != Store(s) && other.Exists(a.Layout, name) {
			return fmt.Errorf("%s is a %s, not a %s (`%s %s show %s`)", name, other.Noun(), s.noun, product.Command, other.Name(), name)
		}
	}
	if len(have) == 0 {
		return fmt.Errorf("no %s %q: there are no %s installed", s.noun, name, s.name)
	}
	return fmt.Errorf("no %s %q (have: %s)", s.noun, name, strings.Join(have, ", "))
}

func storeFor(h hooks.Hook) *hookStore {
	if h.On != nil {
		return Hooks
	}
	return Clocked
}

func storeNamed(l Layout, name string) *hookStore {
	if Hooks.Exists(l, name) {
		return Hooks
	}
	return Clocked
}

func (x *Hook) worded(v *HookView, now time.Time) {
	w := x.store.storeWords
	on := ""
	if v.On != nil {
		on = v.On.String()
	}
	said := w.said(hookWording{program: x.Program() != nil, description: v.Description, schedule: v.ScheduleText, on: on, batch: v.Batch})
	v.ProblemsTitle, v.AccessTitle, v.FileTitle = w.problemsTitle, said.accessTitle, said.fileTitle
	v.About, v.FireNote, v.BatchText = said.about, said.fireNote, said.batchText
	v.ListText = w.listText(v.ScheduleText, v.When)
	v.ReadOnlyNote = readOnlyNote(x.Name())
	if w.onEvents {
		v.Tag = words.Capitalize(v.Called)
		v.SampleEvent = sampleEvent(v.On)
		v.Facts = []Fact{{Label: "Runs", Text: v.When}, {Label: "Last event", Text: lastEvent(v.Dependencies, now)}}
	} else {
		v.NextRunText = noNextRun
		if v.NextRunAt != nil {
			v.NextRunText = words.When(*v.NextRunAt, now)
		}
		v.Facts = []Fact{{Label: "Schedule", Text: v.ListText}, {Label: "Next run", Text: v.NextRunText}}
		if x.Program() == nil {
			v.ModelText = cmp.Or(v.AgentModel, v.Model)
			if v.ModelText == "" {
				v.ModelText, v.ModelDefault = backendDefault, true
			}
		}
	}
	wordRows(v.Dependencies, x.Name())
	for i, ac := range v.Actions {
		v.Actions[i].Help = w.help(ac.Name, v.Trusted)
		if ac.Name == "turn-on" && ac.Review {
			v.Actions[i].Confirm = &Confirm{Title: trustAndTurnOn, Text: said.turnOnNote}
		}
	}
}

func lastEvent(rows []DependencyRow, now time.Time) string {
	for _, r := range rows {
		if r.Stream != nil && r.Stream.LastEventAt != nil {
			return words.When(*r.Stream.LastEventAt, now)
		}
	}
	return noNextRun
}
