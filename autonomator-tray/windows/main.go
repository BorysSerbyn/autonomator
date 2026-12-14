package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/app"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/instance"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/shell"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("autonomator-windows: ")
	dir := flag.String("app", "", "the app's share folder, holding install.env (default: found beside this program)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: autonomator-windows [--app <folder>] setup|settings|automations|automation <name> [review|gaps|run <id>]|stream <name>|notifications|updates|template-updates")
		flag.PrintDefaults()
	}
	flag.Parse()
	w, err := window(flag.Args())
	if err != nil {
		log.Print(err)
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*dir, w); err != nil {
		log.Fatal(err)
	}
}

const StatusEvery = time.Minute

var Size = fyne.NewSize(960, 760)

func window(args []string) (tray.Window, error) {
	if len(args) == 0 {
		return tray.Window{}, errors.New("which window?")
	}
	w := tray.Window{Kind: tray.WindowKind(args[0])}
	switch w.Kind {
	case tray.SetupWindow, tray.SettingsWindow, tray.AutomationsWindow, tray.NotificationsWindow, tray.UpdatesWindow,
		tray.TemplateUpdatesWindow:
		if len(args) == 1 {
			return w, nil
		}
	case tray.AutomationWindow, tray.StreamWindow:
		switch {
		case len(args) == 3 && args[2] == "review" && w.Kind != tray.StreamWindow:
			w.Review, args = true, args[:2]
		case len(args) == 3 && args[2] == "gaps" && w.Kind != tray.StreamWindow:
			w.Gaps, args = true, args[:2]
		case len(args) == 4 && args[2] == "run" && args[3] != "" && w.Kind != tray.StreamWindow:
			w.Run, args = args[3], args[:2]
		}
		if len(args) == 2 && args[1] != "" {
			w.Name = args[1]
			return w, nil
		}
		return w, fmt.Errorf("which %s?", w.Kind)
	default:
		return w, fmt.Errorf("no %q window", args[0])
	}
	return w, fmt.Errorf("the %s window takes no arguments", w.Kind)
}

const lockName = "window"

var ReplaceWait = 3 * time.Second

func asked(line string) (tray.Window, bool) {
	var args []string
	if json.Unmarshal([]byte(line), &args) != nil {
		return tray.Window{}, false
	}
	w, err := window(args)
	return w, err == nil
}

const appIconFile = "app.png"

func appIcon(icons string) fyne.Resource {
	b, err := os.ReadFile(filepath.Join(icons, appIconFile))
	if err != nil {
		log.Printf("the app's icon: %v", err)
		return nil
	}
	return fyne.NewStaticResource(appIconFile, b)
}

func run(dir string, which tray.Window) error {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return err
	}
	info, err := app.Discover(exe, dir)
	if err != nil {
		return err
	}
	id := info.BundleID
	if id == "" {
		id = info.Command
	}
	holder, err := instance.Replace(instance.Dir(os.Getenv, id), lockName, ReplaceWait)
	if err != nil {
		return err
	}
	defer holder.Release()

	c := cli.CLI{Path: info.CLI, Command: info.Command}
	ui.AppName = info.Name
	a := fyneapp.NewWithID(id + ".windows")
	if icon := appIcon(info.Icons); icon != nil {
		a.SetIcon(icon)
	}
	a.Settings().SetTheme(ui.Theme())
	w := a.NewWindow(info.Name)
	sh := shell.New(c, w, ui.Background, info.Name)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var last *contract.RunStatus
	go c.Follow(ctx, func(s *contract.RunStatus) {
		fyne.Do(func() {
			last = s
			sh.Update(s)
		})
	})
	go func() {
		for range time.Tick(15 * time.Second) {
			fyne.Do(func() { sh.Update(last) })
		}
	}()
	go func() {
		for range time.Tick(ui.UsageEvery) {
			fyne.Do(sh.LoadUsage)
		}
	}()
	w.SetMaster()
	w.SetCloseIntercept(func() {
		sh.Close()
		w.Close()
	})
	ui.Focus = func() { w.Show(); w.RequestFocus() }
	w.SetContent(sh.Content())
	w.Resize(Size)
	w.CenterOnScreen()
	var stopped atomic.Bool
	a.Lifecycle().SetOnStopped(func() {
		stopped.Store(true)
		holder.Release()
	})
	go func() {
		for line := range holder.Raised {
			fyne.Do(func() {
				if stopped.Load() {
					return
				}
				if line == instance.QuitAsk {
					a.Quit()
					return
				}
				w.Show()
				w.RequestFocus()
				if next, ok := asked(line); ok {
					sh.Show(next)
				}
			})
		}
	}()
	go func() {
		for ; !stopped.Load(); time.Sleep(StatusEvery) {
			if u, err := c.UpdateStatus(); err == nil {
				fyne.Do(func() { sh.UpdateStatus(&u) })
			}
		}
	}()
	sh.Show(which)
	w.ShowAndRun()
	return nil
}
