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

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/update"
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

const (
	InstallNote = "It downloads the release, checks it's genuine and installs it, in under a minute; " +
		"the app restarts when it's done."
	BuildNote = "It builds the release from the source checkout and installs it, which takes a few minutes; " +
		"the app restarts when it's done."
)

func (p UpdatePlan) Note() string {
	if p.release != nil {
		return InstallNote
	}
	return BuildNote
}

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

func (p UpdatePlan) Install(ctx context.Context, appRoot string, step func(string), out io.Writer) error {
	if p.release != nil {
		fmt.Fprintf(out, "Installing %s into %s…\n", p.Tag, appRoot)
		return p.src.Install(ctx, *p.release, appRoot, product.TeamID, step, out, installerArgs()...)
	}
	step("Building " + p.Tag + " from the source checkout")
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

type UpdateStatus struct {
	Current          string     `json:"current" desc:"Current is this build's version, Development whether it's a\ndevelopment build rather than a release."`
	Development      bool       `json:"development"`
	Automatic        bool       `json:"automatic" desc:"Automatic is whether automatic updates are on (the update.auto\nsetting, named by Setting)."`
	Setting          string     `json:"setting"`
	AutomaticBlocked string     `json:"automaticBlocked,omitempty" desc:"AutomaticBlocked says why this install isn't updated automatically,\neven with them on; empty when it is."`
	CheckedAt        *time.Time `json:"checkedAt,omitempty" desc:"CheckedAt is when the latest release was last asked for, CheckError\nwhy that failed."`
	CheckError       string     `json:"checkError,omitempty"`
	Latest           string     `json:"latest,omitempty" desc:"Latest is the newest release the last check found (\"\" when there are\nnone, or none was found yet); UpdateAvailable whether it's newer than\nthis build."`
	UpdateAvailable  bool       `json:"updateAvailable"`
	Waiting          string     `json:"waiting,omitempty" desc:"Waiting says why the newer release isn't installing by itself yet (or\nwon't), in words, while automatic updates are on."`
	Installing       bool       "json:\"installing\" desc:\"Installing is true while an update installs, and InstallingTag the\\nrelease, once known (`update progress` says what it's doing).\""
	InstallingTag    string     `json:"installingTag,omitempty"`
}

func (a *App) UpdateStatus(now time.Time) (UpdateStatus, error) {
	st, err := update.LoadAuto(a.Layout.UpdateAuto())
	if err != nil {
		return UpdateStatus{}, err
	}
	out := UpdateStatus{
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
		out.Waiting = st.Waiting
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

func (a *App) RecordUpdate(title, body string) {
	n := notifications.Notification{Kind: notifications.KindApp, Update: true, Title: title, Body: body}
	if _, err := addNotification(a.Layout, n, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
	}
}
