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
	Routines = &hookStore{place: place{name: "routines", noun: "routine", descFiles: []string{RoutineFile, ProgramFile}, dir: Layout.Routines},
		programFile: RoutineFile, dataDir: "program-data", secret: "program", section: "routines", problemsTitle: "Can't schedule"}
	Hooks = &hookStore{place: place{name: "hooks", noun: "hook", descFiles: []string{HookFile, HookPrompt}, dir: Layout.Hooks},
		programFile: HookFile, onEvents: true, dataDir: "hook-data", secret: "hook", section: "hooks", problemsTitle: "Can't run"}
)

const (
	RoutineFile = "routine.yaml"
	ProgramFile = "program.yaml"
	HookFile    = "hook.yaml"
	HookPrompt  = "hook.prompt"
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
	program := x.Program() != nil
	v.AccessTitle, v.FileTitle = "What it can reach", "Routine file"
	trustNote := "Trusting it lets it run for real with what's listed above. Dry runs never need it."
	if program {
		v.AccessTitle, trustNote = "What it runs", "Trusting it lets this executable run, dry runs included."
	}
	for i, ac := range v.Actions {
		if ac.Name == "turn-on" && ac.Review {
			v.Actions[i].Confirm = &Confirm{Title: "Trust and Turn On", Text: trustNote}
		}
	}
	if program {
		v.FileTitle = "Program file"
	}
	switch {
	case x.store.onEvents:
		v.ListText = v.When
		v.About = strings.TrimSpace(v.Description + " It runs when " + v.On.String() + ".")
		v.FireNote = "A dry run intercepts its writes, and needs no trust."
		if program {
			v.FireNote = "A program hook needs trusting even for a dry run."
		} else {
			v.FileTitle = "Prompt file"
			v.BatchText = "One run per event."
			if v.Batch {
				v.BatchText = "One run gets every event that waited for it."
			}
		}
	default:
		v.ListText = cmp.Or(v.ScheduleText, "No schedule")
		v.NextRunText = "None"
		if v.NextRunAt != nil {
			v.NextRunText = v.NextRunAt.Local().Format("Mon Jan 2 15:04")
		}
		v.About = v.Description
		if v.ScheduleText != "" {
			v.About = strings.TrimSpace(v.About + " Runs: " + v.ScheduleText + ".")
		}
	}
	for i, ac := range v.Actions {
		v.Actions[i].Help = x.store.help(ac.Name, v.Trusted)
	}
}

func (s *hookStore) help(action string, trusted bool) string {
	switch {
	case action == "turn-on" && s.onEvents && trusted:
		return "Turn it on again: it runs on its events"
	case action == "turn-on" && s.onEvents:
		return "Review what it does and what tells it, then turn it on"
	case action == "turn-on" && trusted:
		return "Run it on its schedule again"
	case action == "turn-on":
		return "Review what it can reach, then turn it on"
	case action == "pause" && s.onEvents:
		return "Turn it off: it no longer runs on its events"
	case action == "pause":
		return "Stop running it on its schedule"
	case action == "resume" && s.onEvents:
		return "Turn it on again: it runs on its events"
	case action == "resume":
		return "Run it on its schedule again"
	}
	return ""
}

func streamWords(v *StreamView) {
	v.FileTitle, v.HooksTitle = "Stream file", "Hooks listening"
	v.TrustNote = "Turning on a hook that listens to it trusts it too; Turn On trusts it alone."
	var names []string
	for _, d := range v.Dependents {
		names = append(names, d.Name)
	}
	switch len(names) {
	case 0:
		v.ListText, v.HooksText = "No hook listens", "No hook listens to it, so it doesn't run."
	case 1:
		v.ListText, v.HooksText = "Heard by "+names[0], "1 hook"
	default:
		v.ListText, v.HooksText = "Heard by "+strings.Join(names, ", "), fmt.Sprintf("%d hooks", len(names))
	}
	for i, e := range v.Events {
		v.Events[i].HooksText = "No hook acts on it"
		if len(e.Hooks) > 0 {
			v.Events[i].HooksText = "Heard by " + strings.Join(e.Hooks, ", ")
		}
	}
	for i, ac := range v.Actions {
		v.Actions[i].Help = map[string]string{
			"turn-on": "Trust it: turning on a hook that listens to it trusts it too; this trusts it alone",
			"pause":   "Stop it: the hooks listening hear nothing until it's resumed",
			"resume":  "Run it again",
		}[ac.Name]
	}
}

type Section struct {
	Name       string `json:"name" jsonschema:"enum=routines,enum=hooks,enum=streams" desc:"Name is the section's, as views' section says it."`
	Noun       string `json:"noun" desc:"Noun is what one of its things is called (\"routine\", \"hook\",\n\"stream\"), for sentences such as a bug report's."`
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle,omitempty"`
	Empty      string `json:"empty" desc:"Empty is what its list says with nothing in it."`
	Footer     string `json:"footer,omitempty" desc:"Footer is what its list says under it."`
	TurnOnHelp string `json:"turnOnHelp,omitempty" desc:"TurnOnHelp and ReviewHelp are its list rows' turn-on tooltips: when\nthere's nothing new to trust, and when there is."`
	ReviewHelp string `json:"reviewHelp,omitempty"`
	StaleTitle string `json:"staleTitle" desc:"StaleTitle and StaleText say that the scheduler isn't updating its\nstatus, above its list."`
	StaleText  string `json:"staleText"`
}

func Sections() []Section {
	stale := func(s Section) Section {
		s.StaleTitle, s.StaleText = "Not responding", "The scheduler isn't updating its status, so what's shown may be out of date."
		return s
	}
	return []Section{
		stale(Section{Name: Routines.section, Noun: Routines.noun, Title: "Routines", Empty: "No routines installed.",
			TurnOnHelp: "Turn it on: it has nothing new to trust", ReviewHelp: "Review it, then turn it on"}),
		stale(Section{Name: Hooks.section, Noun: Hooks.noun, Title: "Hooks", Subtitle: "Prompts and programs run when something happens, instead of on a schedule.",
			Empty: "No hooks.", Footer: "Add a hook or a stream from a terminal: `" + product.Command + " guide hooks` says how.",
			TurnOnHelp: "Turn it on: it has nothing new to trust", ReviewHelp: "Review it, then turn it on"}),
		stale(Section{Name: Streams.Name(), Noun: Streams.Noun(), Title: "Streams", Empty: "No streams."}),
	}
}

var singleSetupGroups = map[string]bool{StepTemplates: true, StepBackend: true, StepUsage: true, StepMCP: true}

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

var setupGroups = map[string]string{
	StepTemplates: "Templates", StepBackend: "Model backend", StepUsage: "Plan usage", StepMCP: "Claude Code",
	StepFix: "Routines to fix", StepSignIn: "Sign-ins", StepTurnOn: "Turn on routines", StepApp: "Apps to keep running",
	StepPermission: "Permissions", StepData: "Data",
}

func setupProgress(step string, done, of int) string {
	switch step {
	case StepFix:
		switch left := of - done; left {
		case 0:
			return "All fixed"
		case 1:
			return "1 to fix"
		default:
			return fmt.Sprintf("%d to fix", left)
		}
	case StepSignIn:
		return fmt.Sprintf("%d of %d signed in", done, of)
	case StepTurnOn:
		return fmt.Sprintf("%d of %d on", done, of)
	case StepApp:
		return fmt.Sprintf("%d of %d running", done, of)
	case StepPermission:
		return fmt.Sprintf("%d of %d allowed", done, of)
	}
	return fmt.Sprintf("%d of %d done", done, of)
}
