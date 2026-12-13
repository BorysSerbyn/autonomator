package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const AutoUpdateSetting = "update.auto"

var FindReleaseToken = update.Token

func ReleaseSource(ctx context.Context) update.Source {
	if product.PublicReleases {
		return update.Source{Web: product.ReleaseWeb, API: product.ReleaseAPI, Repo: product.ReleaseRepo}
	}
	token, accounts := FindReleaseToken(ctx, product.ReleaseAPI, product.ReleaseRepo)
	return update.Source{API: product.ReleaseAPI, Repo: product.ReleaseRepo, Token: token, Accounts: accounts}
}

type UpdatePlan struct {
	Tag     string
	release *update.Release
	src     update.Source
	dir     string
}

func (p UpdatePlan) Downloads() bool { return p.release != nil }

func (a *App) PlanUpdate(ctx context.Context) (UpdatePlan, error) {
	plan, err := a.planUpdate(ctx)
	if rerr := update.RecordCheck(a.Layout.UpdateAuto(), plan.Tag, plan.Downloads(), err, time.Now()); rerr != nil {
		logf("update: %v", rerr)
	}
	return plan, err
}

func (a *App) planUpdate(ctx context.Context) (UpdatePlan, error) {
	src := ReleaseSource(ctx)
	rel, err := src.Latest(ctx)
	if err != nil {
		return UpdatePlan{}, fmt.Errorf("can't read the releases: %w", err)
	}
	if rel.Tag != "" {
		if name, err := update.AssetName(rel.Version()); err == nil {
			if _, ok := rel.Asset(name); ok {
				return UpdatePlan{Tag: rel.Tag, release: &rel, src: src}, nil
			}
		}
	}
	dir, err := a.sourceDir()
	if err != nil {
		return UpdatePlan{}, fmt.Errorf("no published release has a download for this machine, and %w", err)
	}
	tag, err := update.SourceLatest(ctx, dir)
	if err != nil {
		return UpdatePlan{}, err
	}
	return UpdatePlan{Tag: tag, dir: dir}, nil
}

func (p UpdatePlan) Install(ctx context.Context, appRoot string, step func(said.Text), out io.Writer) error {
	if p.release != nil {
		fmt.Fprintf(out, "Installing %s into %s…\n", p.Tag, appRoot)
		return p.src.Install(ctx, *p.release, appRoot, product.TeamID, step, out, installerArgs()...)
	}
	step(said.So("update-building", p.Tag))
	fmt.Fprintf(out, "Building %s from %s…\n", p.Tag, p.dir)
	return update.BuildInstall(ctx, p.dir, p.Tag, out, installerArgs()...)
}

func (a *App) sourceDir() (string, error) {
	if vals, err := a.Settings(); err == nil {
		if dir := vals.String("update.source-dir"); dir != "" {
			return dir, nil
		}
	}
	if product.SourceDir == "" {
		return "", errors.New("no source checkout is known to build from: set one with `" + product.Command + " settings set update.source-dir <path>`")
	}
	return product.SourceDir, nil
}

func InstalledApp() (root, installer string, err error) {
	templates, err := product.Templates()
	if err != nil {
		return "", "", err
	}
	resources := filepath.Dir(templates)
	installer = filepath.Join(resources, update.InstallerName)
	if _, err := os.Stat(installer); err != nil {
		return "", "", errors.New("this build isn't an installed app (it has no " + update.InstallerName +
			"): install a release with install.sh, or build and install one with `make install`")
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err == nil && strings.Contains(exe, string(filepath.Separator)+"Cellar"+string(filepath.Separator)) {
		return "", "", errors.New("this app was installed by Homebrew: update or remove it with brew " +
			"(`brew upgrade " + product.Folder + "`, `brew uninstall " + product.Folder + "`)")
	}
	return filepath.Dir(filepath.Dir(resources)), installer, nil
}

func Development() bool { return strings.Contains(product.Version, "-") }

var autoBlocked = func() string {
	if Development() {
		return "this is a development build: install releases with `" + product.Command + " update`, or build with `make install`"
	}
	if _, _, err := InstalledApp(); err != nil {
		return err.Error()
	}
	return ""
}

type UpdateFacts struct {
	Current          string     `json:"current"`
	Development      bool       `json:"development"`
	Automatic        bool       `json:"automatic"`
	Setting          string     `json:"setting"`
	AutomaticBlocked string     `json:"automaticBlocked,omitempty"`
	CheckedAt        *time.Time `json:"checkedAt,omitempty"`
	CheckError       string     `json:"checkError,omitempty"`
	Latest           string     `json:"latest,omitempty"`
	UpdateAvailable  bool       `json:"updateAvailable"`
	Waiting          said.Text  `json:"waiting,omitzero"`
	Installing       bool       `json:"installing"`
	InstallingTag    string     `json:"installingTag,omitempty"`
}

func (a *App) UpdateStatus(now time.Time) (UpdateFacts, error) {
	st, err := update.LoadAuto(a.Layout.UpdateAuto())
	if err != nil {
		return UpdateFacts{}, err
	}
	out := UpdateFacts{
		Current: product.Version, Development: Development(), Setting: AutoUpdateSetting,
		AutomaticBlocked: autoBlocked(),
		CheckedAt:        st.CheckedAt, CheckError: st.CheckError,
		Latest: st.Latest, UpdateAvailable: update.Newer(product.Version, st.Latest),
	}
	if vals, err := a.Settings(); err == nil {
		out.Automatic = vals.Bool(AutoUpdateSetting)
	}
	state, p, err := update.Latest(a.Layout.UpdateProgress(), a.Layout.UpdateLock(), a.Layout.UpdateLog(), now)
	if err != nil {
		return out, err
	}
	out.Installing = state == update.StateInstalling
	if out.Installing {
		out.InstallingTag = p.Tag
	}
	if out.Automatic && out.AutomaticBlocked == "" && out.UpdateAvailable && !out.Installing {
		out.Waiting = st.WaitingSays
		if st.Waiting != "" {
			out.Waiting = said.So("text", st.Waiting)
		}
	}
	return out, nil
}

func (a *App) ReleaseNotes(ctx context.Context, tag string) (update.Notes, error) {
	if tag == "" {
		if Development() {
			return update.Notes{}, errors.New("this is a development build (" + product.Version + "): it has no release notes")
		}
		tag = "v" + product.Version
	}
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	return update.CachedNotes(ctx, ReleaseSource(ctx), a.Layout.ReleaseNotes(), tag, time.Now())
}

const (
	DetachedUpdateEnv = "AUTONO_DETACHED_UPDATE"
	AutoUpdateEnv     = "AUTONO_AUTO_UPDATE"
)

var updateCommand = func(a *App, env []string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "--config", a.Layout.Config(), "update")
	cmd.Env = append(os.Environ(), env...)
	return cmd, nil
}

func (a *App) StartDetachedUpdate(automatic bool) error {
	env := []string{DetachedUpdateEnv + "=1"}
	if automatic {
		env = append(env, AutoUpdateEnv+"=1")
	}
	cmd, err := updateCommand(a, env)
	if err != nil {
		return err
	}
	logf, err := os.OpenFile(a.Layout.UpdateLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = logf.Close() }()
	cmd.Stdout, cmd.Stderr = logf, logf
	return startDetached(cmd, a.Layout.UpdateLog())
}

func (a *App) recordUpdate(title, body said.Text) {
	n := notifications.Notification{Source: notifications.SourceSystem, Target: runstatus.Target{Action: "show-updates"}, Says: title, BodySays: body}
	if _, err := addNotification(a.Layout, n, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
	}
}

type UpdateOutput struct {
	Current         string `json:"current"`
	Latest          string `json:"latest" desc:"Latest is the newest release tag, empty when there are none."`
	UpdateAvailable bool   `json:"updateAvailable"`
	Updated         bool   `json:"updated"`
	Started         bool   `json:"started,omitempty" desc:"Started is true when --detach started the update in the background."`
	InProgress      bool   `json:"inProgress" desc:"InProgress is true while an update is installing (this one, or one\nstarted before)."`
	Note            string `json:"note,omitempty" desc:"Note says what installing involves, for frontends to show before they\nstart one (set when an update is available)."`
	Builds          bool   `json:"-"`
}

type UpdateProgress struct {
	State      string     `json:"state" jsonschema:"enum=none,enum=installing,enum=done,enum=failed" desc:"State is none (no update has run), installing, done or failed."`
	Tag        string     `json:"tag,omitempty" desc:"Tag is the release being installed, once known."`
	Step       string     `json:"step,omitempty" desc:"Step is what it's doing (or last did), in words."`
	Detail     string     `json:"detail,omitempty" desc:"Detail is the latest line of the step's output (a build's), if any."`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Error      string     `json:"error,omitempty" desc:"Error is why it failed."`
	Log        string     `json:"log" desc:"Log is the file a detached update writes its whole output to."`
	Text       string     `json:"text" desc:"Text says where it stands, in words (\"Updating to v2.0.0: building\", \"The update failed: …\")."`
	StepSays   said.Text  `json:"stepSays,omitzero" desc:"StepSays and ErrorSays are Step and Error as values, as the core gives\nthem; frontends read Step, Error and Text."`
	ErrorSays  said.Text  `json:"errorSays,omitzero"`
}

func (a *App) UpdateProgress(now time.Time) (UpdateProgress, error) {
	state, p, err := update.Latest(a.Layout.UpdateProgress(), a.Layout.UpdateLock(), a.Layout.UpdateLog(), now)
	out := UpdateProgress{State: state, Tag: p.Tag, Step: p.Step, StepSays: p.StepSays, Detail: p.Detail, FinishedAt: p.FinishedAt,
		Error: p.Error, ErrorSays: p.ErrorSays, Log: a.Layout.UpdateLog()}
	if !p.StartedAt.IsZero() {
		out.StartedAt = &p.StartedAt
	}
	return out, err
}

func (r UpdateOutput) Result() said.Text {
	return said.So("update-result", r.Current, r.Latest, fmt.Sprint(r.Updated), fmt.Sprint(r.UpdateAvailable))
}

type UpdateRequest struct {
	Check, Detach bool
	Log           io.Writer
}

func (a *App) Update(ctx context.Context, r UpdateRequest) (UpdateOutput, error) {
	detached := os.Getenv(DetachedUpdateEnv) == "1"
	automatic := detached && os.Getenv(AutoUpdateEnv) == "1"
	progress := update.NewReporter("", said.Text{})
	if !r.Check {
		unlock, err := filelock.Lock(a.Layout.UpdateLock(), false)
		if errors.Is(err, filelock.ErrHeld) {
			return UpdateOutput{}, errors.New("an update is already installing (log: " + a.Layout.UpdateLog() + ")")
		}
		if err != nil {
			return UpdateOutput{}, err
		}
		if r.Detach {
			unlock()
		} else {
			defer unlock()
			progress = update.NewReporter(a.Layout.UpdateProgress(), said.So("update-checking"))
		}
	}
	latest := ""
	failed := func(err error) (UpdateOutput, error) {
		progress.Finish(said.Text{}, err)
		if detached {
			how := map[bool]string{true: "automatic"}[automatic]
			a.recordUpdate(said.So("update-failed", latest, how), said.So("update-failed-body", how, product.Version).With(said.TextOf(err)))
		}
		return UpdateOutput{}, err
	}
	plan, err := a.PlanUpdate(ctx)
	if err != nil {
		return failed(err)
	}
	latest = plan.Tag
	progress.Tag(latest)
	res := UpdateOutput{Current: product.Version, Latest: plan.Tag, UpdateAvailable: update.Newer(product.Version, plan.Tag)}
	res.Builds = !plan.Downloads()
	if r.Check {
		res.InProgress = update.Installing(a.Layout.UpdateLock())
	}
	if res.UpdateAvailable && automatic && !plan.Downloads() {
		return failed(errors.New(latest + " has no download for this computer, and automatic updates install only downloads (`" +
			product.Command + " update` builds it from the source checkout)"))
	}
	var appRoot string
	if res.UpdateAvailable && !r.Check && plan.Downloads() {
		if appRoot, _, err = InstalledApp(); err != nil {
			return failed(err)
		}
	}
	if res.UpdateAvailable && !r.Check && r.Detach {
		started := update.NewReporter(a.Layout.UpdateProgress(), said.So("update-starting"))
		started.Tag(latest)
		if err := a.StartDetachedUpdate(false); err != nil {
			started.Finish(said.Text{}, err)
			return UpdateOutput{}, err
		}
		res.Started, res.InProgress = true, true
		return res, nil
	}
	if res.UpdateAvailable && !r.Check {
		if err := plan.Install(ctx, appRoot, progress.Step, io.MultiWriter(r.Log, progress)); err != nil {
			return failed(err)
		}
		res.Updated = true
		if detached {
			a.recordUpdate(said.So("updated-to", strings.TrimPrefix(latest, "v")), said.So("updated-body", map[bool]string{true: "automatic"}[automatic]))
		}
	}
	if !r.Check {
		progress.Finish(res.Result(), nil)
	}
	return res, nil
}

func (a *App) UninstallCommand(ctx context.Context, installer string, purge bool) *exec.Cmd {
	args := []string{"uninstall", "--config", a.Layout.Config()}
	if purge {
		args = append(args, "--purge")
	}
	return update.InstallerCommand(ctx, installer, args...)
}
