package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func newProvidersInstallCmd() *cobra.Command {
	var yes, watch bool
	install := &cobra.Command{
		Use:   "install <name>",
		Short: "Install the app that serves a provider's models on this computer, open it, and add the provider",
		Long: "For what `" + product.Command + " providers offers` lists with steps (Apple Intelligence, on a Mac). It installs the app, trusts the scripts that come " +
			"with " + product.Command + " to open and quit it, opens it and adds the provider, without asking anything in between. A step that fails ends it, and says why; " +
			"run again, it goes on from there.",
		Args: cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			i := slices.IndexFunc(api.KnownAPIs, func(k api.KnownAPI) bool { return k.Needs() != "" && k.Connection == args[0] })
			if i < 0 {
				return fmt.Errorf("nothing called %s can be installed here: `%s providers offers` says what can be added", args[0], product.Command)
			}
			known := api.KnownAPIs[i]
			if !yes {
				return fmt.Errorf("this runs `%s` and trusts the app's scripts to run here (`%s providers offers --json` has them): add --yes to go ahead", known.Install, product.Command)
			}
			say := func(any) {}
			if watch {
				_, say = eachOnALine(cmd.Context(), cmd.OutOrStdout())
			}
			is := installsProvider(cmd.Context(), own, known, terminal{nil, io.Discard, io.Discard}, func(is views.ProviderInstall) { say(is) })
			if !watch {
				if err := emit(cmd, is, installText(is)); err != nil {
					return err
				}
			}
			if is.Failed {
				return reported(errors.New(is.Text))
			}
			return nil
		}),
	}
	install.Flags().BoolVar(&yes, "yes", false, "go ahead: install the app and trust its scripts")
	watchFlag(install, &watch)
	jsonFlag(install.Flags(), views.ProviderInstall{})
	return install
}

func installText(is views.ProviderInstall) string {
	var text []string
	for _, s := range is.Steps {
		text = append(text, fmt.Sprintf("%-8s %s", s.State, s.Title))
		if s.Why != "" {
			text = append(text, "         "+s.Why)
		}
	}
	return strings.Join(append(text, is.Text), "\n")
}

type stepFailed struct{ why, fix, url string }

func (e *stepFailed) Error() string { return e.why }

type terminal struct {
	in          io.Reader
	out, errOut io.Writer
}

func installsProvider(ctx context.Context, own *engine.CommandsOwn, known api.KnownAPI, at terminal, shows func(views.ProviderInstall)) views.ProviderInstall {
	is := views.ProviderInstall{Name: known.Connection, Steps: views.InstallSteps(known)}
	does := map[views.InstallStep]func() error{
		views.InstallsTheApp:   func() error { return installsApp(known, at) },
		views.TrustsItsScripts: func() error { return trustsShippedApp(ctx, own, known) },
		views.OpensIt:          func() error { return own.OpenExternalApp(ctx, known.Needs()) },
		views.AddsTheProvider:  func() error { return addsKnown(ctx, own, known, &is.Name) },
	}
	show := func() {
		now := is
		now.Steps = slices.Clone(is.Steps)
		shows(now)
	}
	for i, step := range is.Steps {
		is.Steps[i].State, is.Text = views.StepRunning, is.Steps[i].Title
		show()
		if err := does[step.Does](); err != nil {
			at := &is.Steps[i]
			at.State, at.Why = views.StepFailed, words.Capitalize(views.Worded(err).Error())
			if known, says := errors.AsType[*stepFailed](err); says {
				at.Fix, at.URL = known.fix, known.url
			}
			is.Failed, is.Text = true, at.Title+" failed: "+at.Why
			show()
			return is
		}
		is.Steps[i].State = views.StepDone
	}
	is.Done, is.Text = true, "Added "+is.Name
	show()
	return is
}

func installsApp(known api.KnownAPI, at terminal) error {
	if _, err := exec.LookPath(known.Needs()); err == nil {
		return nil
	}
	if with := known.With; with.Command != "" {
		if _, err := exec.LookPath(with.Command); err != nil {
			return &stepFailed{with.Name + " isn't installed", "Install it from " + with.Site + ", then try again. Nothing was added.", "https://" + with.Site}
		}
	}
	var said bytes.Buffer
	if err := runShell(known.Install, at.in, at.out, io.MultiWriter(at.errOut, &said)); err != nil {
		return &stepFailed{fmt.Sprintf("`%s` failed: %s", known.Install, cmp.Or(words.Clip(strings.TrimSpace(said.String()), words.LineCap), err.Error())), "Run it in a terminal to see all it says, then try again. Nothing was added.", ""}
	}
	if _, err := exec.LookPath(known.Needs()); err != nil {
		return &stepFailed{fmt.Sprintf("`%s` went well, but there's no %s command", known.Install, known.Needs()), "Open a new terminal and see whether it's there, then try again. Nothing was added.", ""}
	}
	return nil
}

func addsShippedApp(ctx context.Context, own *engine.CommandsOwn, known api.KnownAPI) error {
	folder, err := os.MkdirTemp("", "app-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	if err := unpackScripts(known.App, folder); err != nil {
		return err
	}
	_, err = own.Add(ctx, engine.Apps, known.Needs(), filepath.Join(folder, apps.File), false)
	return err
}

func trustsShippedApp(ctx context.Context, own *engine.CommandsOwn, known api.KnownAPI) error {
	name := known.Needs()
	v, err := own.AppView(name)
	if err != nil {
		if err := addsShippedApp(ctx, own, known); err != nil {
			return err
		}
		if v, err = own.AppView(name); err != nil {
			return err
		}
	}
	if v.Trusted {
		return nil
	}
	if !isAsShipped(v, known) {
		return &stepFailed{"the app " + name + " is here already, with other scripts than the ones that come with " + product.Command,
			"Review them, and trust them yourself: `" + product.Command + " apps trust " + name + "`.", ""}
	}
	r, err := own.ReviewTrust(engine.Apps, name)
	if err != nil {
		return err
	}
	_, err = own.ApplyTrust(engine.Apps, name, r, false)
	return err
}

func isAsShipped(v engine.AppFacts, known api.KnownAPI) bool {
	for name, is := range map[string]*engine.ScriptFacts{"running": v.RunningScript, "start": v.Start, "stop": v.Stop} {
		if is == nil || is.Checksum != programs.ChecksumText(known.Script(name)) {
			return false
		}
	}
	return true
}

func addsKnown(ctx context.Context, own *engine.CommandsOwn, known api.KnownAPI, name *string) error {
	offers, err := own.ProviderOffers(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(offers, func(o engine.ProviderOffer) bool { return o.App == known.Needs() })
	if i < 0 {
		return fmt.Errorf("%s isn't offered any more", known.Title)
	}
	if there := offers[i].Added; len(there) > 0 {
		*name = there[0]
		return nil
	}
	*name = offers[i].Name
	_, err = own.AddProvider(*name, known.Fields(), false)
	return err
}
