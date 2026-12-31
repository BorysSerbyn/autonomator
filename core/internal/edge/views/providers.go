package views

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type ProviderView struct {
	Name         string             `json:"name"`
	Title        string             `json:"title" desc:"Title is what to call it: Claude Code, Codex, or its name."`
	Subtitle     string             `json:"subtitle" desc:"Subtitle says what it is and what uses it (\"Your Claude plan · 2 automations use it\")."`
	Path         string             `json:"path" desc:"Path is its file."`
	Description  string             `json:"description,omitempty"`
	RunsOn       string             `json:"runsOn,omitempty" desc:"RunsOn says what runs prompts on it (\"Your Claude plan\", \"qwen3:8b at desk:11434\")."`
	Experimental bool               `json:"experimental,omitempty"`
	Enabled      bool               `json:"enabled" desc:"Enabled is false while it's disabled: nothing can run on it, and its file and key stay."`
	Health       runstatus.Health   `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its colour: error for a problem that would keep an automation from using it, whether or not one does, attention for one that wouldn't (its usage limit reached), ok, or none while it's disabled or not checked yet. HealthText says it in words."`
	HealthText   string             `json:"healthText"`
	Problems     []SetupProblem     `json:"problems,omitempty" desc:"Problems are what's wrong with it and with the app that serves it, each with its fix and the actions that take it."`
	UsedBy       []string           `json:"usedBy" desc:"UsedBy are the automations that are on and run on it. UsedByText counts them."`
	UsedByText   string             `json:"usedByText"`
	Usage        *ProviderUsage     `json:"usage,omitempty" desc:"Usage is how much of it is used, once it was read."`
	SignIn       ProviderSignInView `json:"signIn"`
	Settings     []ProviderSetting  `json:"settings" desc:"Settings are the ones that matter for it, in the order to show them. The settings command lists them all."`
	Actions      Actions            `json:"actions" desc:"Actions are what can be done to it now: check, enable or disable, and remove."`
	URL          string             `json:"url,omitempty"`
	Model        string             `json:"model,omitempty"`
	Models       []string           `json:"models,omitempty" desc:"Models are the ones to offer for it: those its server says it has, when last asked, or Claude Code's names for the newest. Another can be typed."`
	Efforts      []string           `json:"efforts" desc:"Efforts are the ones it takes; none, when it takes none."`
	Context      int                `json:"context,omitempty"`
	App          string             `json:"app,omitempty"`
	KeepAlive    string             `json:"keepAlive,omitempty"`
}

type ProviderUsage struct {
	Text         string      `json:"text" desc:"Text says it in a line: the fullest window (\"61% of the week\", \"$0.84 of $2.00 in 5h\"), or why there's nothing to say."`
	Percent      *float64    `json:"percent,omitempty" desc:"Percent is how full that window is, 0 to 100, for a bar; absent with no limit to measure against. LimitPercent is where on the bar the limit is."`
	LimitPercent *float64    `json:"limitPercent,omitempty"`
	Over         bool        `json:"over" desc:"Over is true past the limit: scheduled runs on it don't start."`
	Report       UsageReport `json:"report"`
}

type ProviderSignInView struct {
	Title     string   `json:"title" desc:"Title names the row (\"Sign-in\", \"Key\"), State says where it stands (\"Signed in\", \"Stored\"), Note whose it is and where it's kept."`
	State     string   `json:"state"`
	Note      string   `json:"note"`
	KeyStored bool     `json:"keyStored" desc:"KeyStored is whether a key or token of it is stored here; removing the provider deletes it."`
	Actions   []Action `json:"actions" desc:"Actions sign in while it isn't, or store the key (sign-in), and delete a stored one (sign-out)."`
}

type ProviderSetting struct {
	settings.State
	Label       string   `json:"label" desc:"Label names it, and Help says what it does, in words to show; Placeholder is what to show while it's empty."`
	Help        string   `json:"help"`
	Placeholder string   `json:"placeholder,omitempty"`
	Choices     []string `json:"choices,omitempty" desc:"Choices are values to offer: the models its server has, or the apps here. Another can be typed."`
	Needed      bool     `json:"needed,omitempty" desc:"Needed is true for what it can't be without (its URL): there's nothing to reset it to."`
	OfUsage     bool     `json:"ofUsage,omitempty" desc:"OfUsage is true for a limit or a budget, to show beside its usage."`
	AskedAs     string   `json:"askedAs,omitempty" desc:"AskedAs is the flag of \"providers add\" that sets it, for those worth asking before it's added."`
}

type settingWords struct {
	field, label, help, placeholder string
	ofUsage, asked                  bool
}

var providerSettingWords = []settingWords{
	{usage.LimitField, "Usage limit", "Past this share of the 5-hour or weekly limit, scheduled runs don't start. Runs you start still do.", "", true, true},
	{usage.WindowBudgetField, "Budget in any ", "Past either budget, scheduled runs don't start. 0: no limit.", "", true, true},
	{usage.WeeklyBudgetField, "Budget in any 7 days", "0: no limit.", "", true, true},
	{usage.WindowField, "Short budget's length", "At most 7 days.", "", true, false},
	{api.URLField, "URL", "The server's address. Its key is for this server only: another URL needs its key again.", "", false, false},
	{api.ModelField, "Default model", "For " + edge.Nouns + " whose list gives no model for it.", "None", false, true},
	{api.ContextField, "Context size", "How much the model holds at once, prompt and answer together. 0: not known.", "", false, false},
	{api.KeepAliveField, "Keep loaded", "How long the server keeps the model in memory after a run. Ollama heeds it.", "The server's own", false, false},
	{api.AppField, "App that serves it", "Kept open while this provider is enabled.", "None", false, false},
}

func Providers(rows []engine.Provider, now time.Time) []ProviderView {
	out := make([]ProviderView, len(rows))
	for i, r := range rows {
		out[i] = Provider(r, now)
	}
	return out
}

func Provider(p engine.Provider, now time.Time) ProviderView {
	v := ProviderView{
		Name: p.Name, Title: p.Title, Path: p.Path, Description: p.Description, RunsOn: p.RunsOn, Experimental: p.Experimental,
		Enabled: p.Enabled, Health: p.Health, HealthText: providerHealth(p), UsedBy: append([]string{}, p.UsedBy...), UsedByText: usedByText(len(p.UsedBy)),
		SignIn: providerSignIn(p), Settings: providerSettings(p), Actions: providerActions(p),
		URL: p.URL, Model: p.Model, Models: p.Models, Efforts: append([]string{}, p.Efforts...), Context: p.Context, App: p.App, KeepAlive: p.KeepAlive,
	}
	v.Subtitle = strings.TrimPrefix(v.RunsOn+" · "+v.UsedByText, " · ")
	for _, sp := range p.Problems {
		is := SetupProblem{Reason: sp.Reason, Actions: fixActions(sp.FixSaid)}
		is.Text = words.Capitalize(is.Text)
		for i, a := range is.Actions {
			if a.Name == "sign-in" && !p.SignIn.Own {
				is.Actions[i].Label = addKey
			}
		}
		v.Problems = append(v.Problems, is)
	}
	if p.Usage != nil {
		v.Usage = providerUsage(p, now)
	}
	return v
}

func usedByText(n int) string {
	switch n {
	case 0:
		return "No " + edge.Noun + " uses it"
	case 1:
		return "1 " + edge.Noun + " uses it"
	}
	return fmt.Sprintf("%d %s use it", n, edge.Nouns)
}

func providerHealth(p engine.Provider) string {
	switch {
	case !p.Enabled:
		return "Disabled"
	case !p.Checked:
		return "Not checked yet"
	case p.Health == runstatus.HealthError:
		return "Needs fixing"
	case p.Health == runstatus.HealthAttention:
		return "Has a problem"
	}
	return "Working"
}

func providerActions(p engine.Provider) Actions {
	as := engine.Offers{{Name: "check", Of: "providers", Subject: p.Name}, {Name: "enable", Of: "providers", Subject: p.Name}, {Name: "remove", Of: "providers", Subject: p.Name}}
	if p.Enabled {
		as[1].Name = "disable"
	} else {
		as = as[1:]
	}
	out := actions(as)
	for i, a := range out {
		if a.Name == "remove" || a.Name == "disable" && len(p.UsedBy) > 0 {
			out[i].Confirm = &Confirm{Title: strings.TrimSuffix(a.Label, "…") + " " + p.Title + "?", Text: withoutIt(p, a.Name)}
		}
	}
	return out
}

func withoutIt(p engine.Provider, by string) string {
	var used string
	if len(p.UsedBy) > 0 {
		used = usedByText(len(p.UsedBy)) + ": each moves to the next on its list that's set up and enabled, or won't run without one. "
	}
	switch {
	case by == "disable":
		return used + "Nothing can run on it until it's enabled again. Its settings and key stay."
	case p.SignIn.Own:
		return used + "Its settings here are deleted. " + p.Title + " itself stays installed and signed in."
	case p.SignIn.KeyStored:
		return used + "Its settings and its key are deleted."
	}
	return used + "Its settings are deleted."
}

const (
	addKey = "Add Key…"
	signIn = "Sign In…"
)

func signInAction(name, label string, flags ...string) Action {
	return Action{Name: "sign-in", Label: label, Command: append([]string{"auth", "login", name}, flags...)}
}

func providerSignIn(p engine.Provider) ProviderSignInView {
	v := ProviderSignInView{KeyStored: p.SignIn.KeyStored, Actions: []Action{}}
	switch {
	case !p.SignIn.Own:
		v.Title, v.State = "Key", "None stored"
		v.Note = "Kept in your keyring, for " + (api.OpenAICompat{BaseURL: p.URL}).Host() + " only."
		label := addKey
		if p.SignIn.KeyStored {
			v.State, label = "Stored", "Replace Key…"
		} else if p.SignIn.Unknown {
			v.State = "Can't be read"
		}
		v.Actions = append(v.Actions, signInAction(p.Name, label))
	case p.Checked:
		v.Title, v.State = "Sign-in", "Signed in"
		v.Note = p.Title + "'s own. Nothing of it is stored here."
		switch {
		case p.SignIn.SignedOut:
			v.State = "Not signed in"
		case p.SignIn.Unknown:
			v.State = "Not known"
		}
		if p.SignIn.KeyStored {
			v.Note = "A token of yours is stored here, and used in place of " + p.Title + "'s own sign-in."
		}
		if p.SignIn.SignedOut && !product.Server() {
			v.Actions = append(v.Actions, signInAction(p.Name, signIn, "--browser"))
		}
	default:
		v.Title, v.State, v.Note = "Sign-in", "Not checked yet", p.Title+"'s own."
	}
	if v.KeyStored {
		v.Actions = append(v.Actions, Action{Name: "sign-out", Label: "Remove Key", Command: []string{"auth", "logout", p.Name}})
	}
	return v
}

func providerSettings(p engine.Provider) []ProviderSetting {
	out := []ProviderSetting{}
	for _, w := range providerSettingWords {
		i := slices.IndexFunc(p.Settings, func(st settings.State) bool { return st.Key == settings.OfProvider(p.Name, w.field) })
		if i < 0 {
			continue
		}
		is := ProviderSetting{State: p.Settings[i], Label: w.label, Help: w.help, Placeholder: w.placeholder, Needed: w.field == api.URLField, OfUsage: w.ofUsage}
		if w.asked && (w.ofUsage || !p.SignIn.NeedsKey) {
			is.AskedAs = "--" + w.field
		}
		switch w.field {
		case api.ModelField:
			is.Choices = p.Models
		case api.AppField:
			is.Choices = p.Apps
		case api.ContextField:
			if p.TooSmallToAsk {
				is.Help += " It's too small to ask a run how it went: the app's own checks decide."
			}
		case usage.WindowBudgetField:
			is.Label += valueOf(p, usage.WindowField)
		}
		out = append(out, is)
	}
	return out
}

func valueOf(p engine.Provider, field string) string {
	for _, st := range p.Settings {
		if st.Key == settings.OfProvider(p.Name, field) {
			return st.ValueText
		}
	}
	return ""
}

func providerUsage(p engine.Provider, now time.Time) *ProviderUsage {
	r := *p.Usage
	is := &ProviderUsage{Over: r.Over, Report: Usage(r, now)}
	most := r.Fullest()
	percent, _ := most.Share()
	switch {
	case r.Kind == usage.KindNone:
		is.Text = p.NoLimit
	case most == nil && r.Kind == usage.KindPlan:
		is.Text = "Not known yet"
	case most == nil:
		week := r.Windows[len(r.Windows)-1]
		is.Text = money(*week.SpentUSD) + " " + inTheLast(week.Length)
	case r.Kind == usage.KindPlan:
		is.Text = fmt.Sprintf("%.0f%% of %s", percent, planWindow(most.Length))
		is.LimitPercent = &r.LimitPercent
	default:
		is.Text = money(*most.SpentUSD) + " of " + money(*most.BudgetUSD) + " " + inTheLast(most.Length)
	}
	if most != nil {
		percent = min(percent, 100)
		is.Percent = &percent
	}
	return is
}

func planWindow(length string) string {
	if length == "7d" {
		return "the week"
	}
	return "the " + length + " limit"
}

func inTheLast(length string) string { return "in the last " + length }

type ProviderOfferView struct {
	Name         string            `json:"name,omitempty" desc:"Name is what adding it would call it; absent for a server of one's own, which is named after its URL (\"providers try\")."`
	Title        string            `json:"title"`
	About        string            `json:"about" desc:"About says what it is in a line, and State what was found of it here (\"Installed, signed in\", \"Running, 3 models\")."`
	State        string            `json:"state,omitempty"`
	Needs        string            `json:"needs,omitempty" desc:"Needs says what I have to do first, when it's to install it myself."`
	Ready        bool              `json:"ready,omitempty" desc:"Ready is true when prompts could run on it as soon as it's added."`
	Experimental bool              `json:"experimental,omitempty"`
	URL          string            `json:"url,omitempty"`
	Models       []string          `json:"models,omitempty"`
	Choice       string            `json:"choice" desc:"Choice is what a list to choose from calls it: its title, and the automations it's for among those with no provider they can run on."`
	Fits         string            `json:"fits,omitempty" desc:"Fits says which of those automations can run on it, and what the others accept; absent when none is without a provider."`
	Suggested    bool              `json:"suggested,omitempty" desc:"Suggested is true for the one to show first: one that's ready and that those automations can run on, when there is one."`
	Added        []string          `json:"added" desc:"Added are the providers it was already added as."`
	CanAdd       bool              `json:"canAdd" desc:"CanAdd is false while adding it (again) makes no sense: State says why. Anthropic's API can be added more than once, each with a name, key and budgets of its own, and any other when it's there under another name than the one those automations accept."`
	NameTaken    bool              `json:"nameTaken,omitempty" desc:"NameTaken is true when something else has the only name it could have: it can't be added until that goes, as State and Needs say."`
	AsksURL      bool              `json:"asksURL,omitempty" desc:"AsksURL is true when adding it takes a URL first."`
	NeedsKey     bool              `json:"needsKey,omitempty"`
	SignIn       *Action           `json:"signIn,omitempty" desc:"SignIn signs in to it, while it's installed and isn't: before adding it, or after."`
	Settings     []ProviderSetting `json:"settings" desc:"Settings are what it would have once added under Name, to ask before adding it: \"providers try\" has them for another name or URL. NoLimit is why there's no usage limit among them."`
	NoLimit      string            `json:"noLimit,omitempty"`
	NameHelp     string            `json:"nameHelp,omitempty" desc:"NameHelp and KeyHelp say what its name is for and how its key is asked for, where it takes one."`
	KeyHelp      string            `json:"keyHelp,omitempty"`
	Add          []string          `json:"add,omitempty" desc:"Add is the command that adds it, with what's suggested for its Settings: add each that's answered as its askedAs and the answer, and a name typed for it as --name. With Steps, it runs programs on this computer, so show the steps and scripts and ask first."`
	Steps        []ProviderStep    `json:"steps,omitempty"`
	Scripts      []ProviderScript  `json:"scripts,omitempty" desc:"Scripts are what adding it trusts to run here."`
}

type InstallStep int

const (
	InstallsTheApp InstallStep = iota
	TrustsItsScripts
	OpensIt
	AddsTheProvider
)

type ProviderStep struct {
	Does   InstallStep `json:"-"`
	Title  string      `json:"title"`
	Detail string      `json:"detail,omitempty"`
	State  string      `json:"state" jsonschema:"enum=waiting,enum=running,enum=done,enum=failed" desc:"State is how far it got; Why says why it failed, and Fix what to do about it."`
	Why    string      `json:"why,omitempty"`
	Fix    string      `json:"fix,omitempty"`
	URL    string      `json:"url,omitempty" desc:"URL is the page to open for that, when there's one."`
}

type ProviderScript struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

func ProviderOffers(found engine.ProviderOffers) []ProviderOfferView {
	out := []ProviderOfferView{}
	for _, o := range found.Each {
		out = append(out, providerOffer(o))
	}
	out = append(out, ProviderOfferView{Title: "Another server", About: "Any OpenAI-compatible one, by its URL: hosted, or your own.",
		Experimental: true, Added: []string{}, Settings: []ProviderSetting{}, CanAdd: true, AsksURL: true, NameHelp: nameHelp, KeyHelp: keyHelp})
	fits := make([]int, len(out))
	for i := range out {
		fits[i] = saysWhatItFits(&out[i], out, found.Lacking)
		out[i].CanAdd = out[i].CanAdd || fits[i] > 0 && !out[i].NameTaken
	}
	if i := suggested(out, fits, found.Lacking); i >= 0 {
		out[i].Suggested = true
	}
	return out
}

func saysWhatItFits(o *ProviderOfferView, among []ProviderOfferView, lacking []engine.LacksAProvider) int {
	var fits, says []string
	for _, l := range lacking {
		as := slices.DeleteFunc(slices.Clone(l.Accepts), func(name string) bool {
			if o.AsksURL {
				return api.NotHere(name) != "" || slices.ContainsFunc(among, func(other ProviderOfferView) bool { return other.Name == name })
			}
			return name != o.Name
		})
		var accepts []string
		for _, name := range l.Accepts {
			accepts = append(accepts, engine.ProviderTitle(name))
		}
		switch {
		case len(as) == 0:
			only := l.Name + " accepts only " + words.Listed(accepts, "or")
			if !slices.ContainsFunc(l.Accepts, func(name string) bool { return api.NotHere(name) == "" }) {
				only += ", which this computer can't have. Another can be listed on its page"
			}
			says = append(says, only+".")
			continue
		case o.AsksURL:
			says = append(says, l.Name+" can run on one called "+words.Listed(as, "or")+".")
		}
		fits = append(fits, l.Name)
	}
	if o.Choice = o.Title; len(fits) > 0 {
		works := fits[0]
		if len(fits) > 1 {
			works = words.Counted(len(fits), edge.Noun)
		}
		o.Choice += " (works with " + works + ")"
		if !o.AsksURL {
			says = append([]string{words.Listed(fits, "and") + " can run on it."}, says...)
		}
	}
	o.Fits = strings.Join(says, " ")
	return len(fits)
}

func suggested(offers []ProviderOfferView, fits []int, lacking []engine.LacksAProvider) int {
	var listed []string
	for _, l := range lacking {
		listed = append(listed, l.Accepts...)
	}
	rank := func(i int) []int {
		o, place := offers[i], slices.Index(listed, offers[i].Name)
		if place < 0 {
			place = len(listed)
		}
		first := func(is bool) int {
			if is {
				return 0
			}
			return 1
		}
		return []int{first(o.Ready && fits[i] > 0), first(o.CanAdd && fits[i] > 0), -fits[i], first(o.Ready), place}
	}
	best := -1
	for i, o := range offers {
		if (o.CanAdd || fits[i] > 0) && (best < 0 || slices.Compare(rank(i), rank(best)) < 0) {
			best = i
		}
	}
	return best
}

const (
	nameHelp = edge.Titles + " list it by this name."
	keyHelp  = "Add opens a page in your browser to enter it. It's kept in " + secrets.StoreName + "."
)

func adds(as string, asked []ProviderSetting) []string {
	command := []string{"providers", "add", as}
	for _, s := range asked {
		if s.AskedAs != "" && !s.IsDefault {
			command = append(command, s.AskedAs, s.ValueText)
		}
	}
	return command
}

func providerOffer(o engine.ProviderOffer) ProviderOfferView {
	v := ProviderOfferView{Name: o.Name, Title: o.Title, About: o.About, Experimental: o.Experimental, URL: o.URL, Models: o.Served.Names(),
		Added: append([]string{}, o.Added...), CanAdd: len(o.Added) == 0 || o.NeedsKey, NeedsKey: o.NeedsKey, State: offerState(o), Settings: settingsOfNew(engine.Provider{Name: o.Name, Models: o.Served.Names(), Settings: o.Settings, SignIn: engine.ProviderSignIn{NeedsKey: o.NeedsKey}}),
		Ready: ready(o), NoLimit: o.NoLimit}
	v.Add = adds(cmp.Or(o.URL, o.Name), v.Settings)
	if o.NotInstalled {
		v.Needs = words.Capitalize(llm.WithoutItsCommand(o.State.Problem)) + "."
	}
	if o.URL != "" {
		v.NameHelp, v.KeyHelp = nameHelp, keyHelp
	}
	if known, app := api.ServedBy(o.App); app {
		v.Add, v.Steps = []string{"providers", "install", known.Connection, "--yes"}, InstallSteps(known)
		for _, name := range known.Scripts() {
			v.Scripts = append(v.Scripts, ProviderScript{name, known.Script(name)})
		}
	}
	if o.State.SignIn != "" && !o.NotInstalled && !product.Server() {
		in := signInAction(o.State.SignIn, signIn, "--browser")
		v.SignIn = &in
	}
	if o.NameProblem != "" {
		v.CanAdd, v.Ready, v.NameTaken, v.SignIn = false, false, true, nil
		v.State, v.Needs = "There's already a sign-in called "+o.Name, "It has to go before this can be added."
	}
	return v
}

func settingsOfNew(p engine.Provider) []ProviderSetting {
	all := providerSettings(p)
	for i, s := range all {
		if s.Key == settings.OfProvider(p.Name, api.ModelField) && len(p.Models) > 0 {
			all[i].Value, all[i].ValueText, all[i].IsDefault = p.Models[0], p.Models[0], false
		}
	}
	return all
}

func ready(o engine.ProviderOffer) bool {
	return !o.NeedsKey && o.App == "" && o.Served.Problem == "" && !o.NotInstalled && o.State.SignIn == "" && o.State.Problem.IsZero()
}

func offerState(o engine.ProviderOffer) string {
	switch {
	case len(o.Added) > 0 && o.URL == "":
		return "Added"
	case o.NeedsKey:
		return "Needs a key"
	case len(o.Added) > 0:
		return "Added as " + strings.Join(o.Added, ", ")
	case o.App != "" && o.AppInstalled:
		return o.App + " is installed"
	case o.App != "":
		return o.App + " gets installed first"
	case o.URL != "" && o.Served.Unlisted != "":
		return "Running"
	case o.URL != "" && o.Served.Problem == "":
		return "Running, " + words.Counted(len(o.Served.Models), "model")
	case o.URL != "":
		return "Not running"
	case o.NotInstalled:
		return "Not installed"
	case o.State.SignIn != "":
		return "Installed, not signed in"
	case !o.State.Problem.IsZero():
		return words.Capitalize(llm.WithoutItsCommand(o.State.Problem))
	}
	return "Installed, signed in"
}

func InstallSteps(known api.KnownAPI) []ProviderStep {
	return []ProviderStep{
		{Does: InstallsTheApp, Title: "Install " + known.Server, Detail: "With " + cmp.Or(known.With.Name, "its installer"), State: StepWaiting},
		{Does: TrustsItsScripts, Title: "Trust its " + words.Counted(len(known.Scripts()), "script"), Detail: "They open it, quit it and say whether it's running", State: StepWaiting},
		{Does: OpensIt, Title: "Open it", State: StepWaiting},
		{Does: AddsTheProvider, Title: "Add it as a provider", State: StepWaiting},
	}
}

const (
	StepWaiting = "waiting"
	StepRunning = "running"
	StepDone    = "done"
	StepFailed  = "failed"
)

type ProviderInstall struct {
	Name   string         `json:"name"`
	Done   bool           `json:"done" desc:"Done is true once every step is; Failed once one couldn't be, with why in it."`
	Failed bool           `json:"failed"`
	Text   string         `json:"text" desc:"Text says how it went, in a line."`
	Steps  []ProviderStep `json:"steps"`
}

type ServerTriedView struct {
	URL         string   `json:"url"`
	Name        string   `json:"name" desc:"Name is what it would be called: the one given, or one suggested from its URL. NameProblem says why it can't be."`
	NameProblem string   `json:"nameProblem,omitempty"`
	Answers     bool     `json:"answers" desc:"Answers is whether a model API answers there; Text says what was found in a line."`
	NeedsKey    bool     `json:"needsKey"`
	Models      []string `json:"models" desc:"Models are the ones it has, as far as it says so without a key."`
	Added       []string `json:"added" desc:"Added are the providers that have this URL already."`
	Text        string   `json:"text"`

	Settings []ProviderSetting `json:"settings" desc:"Settings are what it would have once added under Name, to ask before adding it: its first model, and the rest at their defaults."`
	Add      []string          `json:"add" desc:"Add is the command that adds it, as an offer's."`
}

func ServerTried(t engine.ServerTried) ServerTriedView {
	is := t.Served
	v := ServerTriedView{URL: t.URL, Name: t.Name, NameProblem: t.NameProblem, Answers: is.Problem == "" || is.NeedsKey, NeedsKey: is.NeedsKey,
		Models: is.Names(), Added: append([]string{}, t.Added...), Settings: settingsOfNew(engine.Provider{Name: t.Name, Models: is.Names(), Settings: t.Settings, SignIn: engine.ProviderSignIn{NeedsKey: t.NeedsKey}})}
	v.Add = adds(t.URL, v.Settings)
	switch {
	case is.NeedsKey:
		v.Text = "It answers, and asks for a key."
	case is.Unreachable:
		v.Text = "Nothing answers at " + t.URL + "."
	case is.Problem != "":
		v.Text = words.Capitalize(is.Problem) + "."
	case !is.Listed:
		v.Text = words.Capitalize(is.Unlisted) + "."
	default:
		v.Text = "It answers, with " + words.Counted(len(is.Models), "model") + "."
	}
	if len(t.Added) > 0 {
		v.Text += " It's added already, as " + strings.Join(t.Added, ", ") + "."
	}
	return v
}
