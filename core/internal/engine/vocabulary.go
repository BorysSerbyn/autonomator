package engine

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

var (
	Routines = &hookStore{place: place{name: "routines", noun: "routine", descFiles: []string{hooks.RoutineFile, hooks.ProgramFile}, dir: Layout.Routines},
		programFile: hooks.RoutineFile, dataDir: "program-data", secret: "program", section: "routines", problemsTitle: "Can't schedule"}
	Hooks = &hookStore{place: place{name: "hooks", noun: "hook", descFiles: []string{hooks.HookFile, hooks.HookPrompt}, dir: Layout.Hooks},
		programFile: hooks.HookFile, onEvents: true, dataDir: "hook-data", secret: "hook", section: "hooks", problemsTitle: "Can't run"}
)

func (l Layout) Routines() string { return l.in("routines") }

func (l Layout) Hooks() string { return l.in("hooks") }

type hookStore struct {
	place
	programFile   string
	onEvents      bool
	dataDir       string
	secret        string
	section       string
	problemsTitle string
}

func (s *hookStore) Files(l Layout) hooks.Store {
	return hooks.Store{Dir: s.dir(l), Noun: s.noun, ProgramFile: s.programFile, OnEvents: s.onEvents}
}

func (s *hookStore) Exists(l Layout, name string) bool { return s.Files(l).Exists(name) }

func (s *hookStore) hash(l Layout, name string) (string, error) {
	if path := s.Files(l).Path(name); filepath.Ext(path) == prompts.Ext {
		return templates.FileHash(path)
	}
	return dirHash(filepath.Join(s.Files(l).Programs(), name))
}

func (s *hookStore) load(l Layout) ([]Installation, []Broken, error) {
	partials, err := hooks.Partials(l.Routines())
	if err != nil {
		return nil, nil, err
	}
	set, err := s.Files(l).Load()
	return folderLoad(set, err, func(r hooks.Hook) Installation { return hookOf(r, s, partials) })
}

func (s *hookStore) add(a *App, name, from string, _ bool) (string, error) {
	r, _, err := a.AddHook(context.Background(), name, from, false)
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

func StoreFor(h hooks.Hook) *hookStore {
	if h.On != nil {
		return Hooks
	}
	return Routines
}

func storeNamed(l Layout, name string) *hookStore {
	if Hooks.Exists(l, name) {
		return Hooks
	}
	return Routines
}

func (x *Hook) worded(v *HookView) {
	v.ProblemsTitle = x.store.problemsTitle
	wordRows(v.Dependencies, x.Name())
	v.About = "Trusting it lets it run for real with what's listed above. Dry runs never need it."
	if x.Program() != nil {
		v.About = "Trusting it lets this executable run, dry runs included."
	}
	switch {
	case x.store.onEvents:
		v.ListText = v.When
		if x.Prompt() != nil {
			v.BatchText = "One run per event."
			if v.Batch {
				v.BatchText = "One run gets every event that waited for it."
			}
		}
	default:
		v.ListText = cmp.Or(v.ScheduleText, "No schedule")
	}
}

func wordRows(rows []DependencyRow, of string) {
	for i := range rows {
		rows[i].TrustedTooText = trustedTooText(rows[i], of)
	}
}

func trustedTooText(r DependencyRow, of string) string {
	switch {
	case !r.TrustedToo:
		return ""
	case r.Stream != nil:
		return "Its stream, " + r.Name + ", is trusted with it: it's what tells " + of + " something happened."
	case r.App != nil:
		return "Its app, " + r.Name + ", is trusted with it: its scripts check whether it's running, start it and stop it."
	}
	return "Its " + r.Called + ", " + r.Name + ", is trusted with it."
}

var actionLabels = map[string]string{
	"run": "Run Now", "dry-run": "Dry Run", "stop": "Stop", "review": "Review", "turn-on": "Turn On", "pause": "Pause",
	"resume": "Resume", "logs": "Logs", "report": "Report a Problem", "fire": "Fire…", "fire-dry-run": "Dry Run…",
	"sign-in": "Sign In", "catch-up": "Catch Up", "dismiss": "Dismiss", "edit": "Edit…", "delete": "Delete…", "memories": "Memories",
	"allow": "Allow…", "open": "Open", "trust": "Review and Trust…", "install": "Install", "connect": "Connect",
}

const reviewedTurnOnLabel = "Turn On…"
