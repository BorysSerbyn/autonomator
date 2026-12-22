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
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/nav"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/shell"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("autonomator-windows: ")
	dir := flag.String("app", "", "the app's share folder, holding install.env (default: found beside this program)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), `usage: autonomator-windows [--app <folder>] '{"kind":"automation","name":"standup","run":"<id>"}'`)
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
	var w tray.Window
	if len(args) != 1 || json.Unmarshal([]byte(args[0]), &w) != nil {
		return w, errors.New("give the window as JSON")
	}
	if nav.Title(w.Kind) != "" && w.Name == "" || (w.Kind == tray.AutomationWindow || w.Kind == tray.StreamWindow) && w.Name != "" {
		return w, nil
	}
	return w, fmt.Errorf("no window %s", args[0])
}

const lockName = "window"

var ReplaceWait = 3 * time.Second

const WordsWait = 5 * time.Second

func asked(line string) (tray.Window, bool) {
	w, err := window([]string{line})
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
	words := make(chan []contract.Section, 1)
	go func() {
		paths, err := c.Within(WordsWait).Paths()
		if err != nil {
			log.Printf("the pages' words: %v", err)
		}
		words <- paths.Sections
	}()
	ui.AppName = info.Name
	a := fyneapp.NewWithID(id + ".windows")
	if icon := appIcon(info.Icons); icon != nil {
		a.SetIcon(icon)
	}
	a.Settings().SetTheme(ui.Theme())
	w := a.NewWindow(info.Name)
	follow := ui.Following(c)
	sh := shell.New(c, w, ui.Background, follow, info.Name, <-words)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var last *contract.RunStatus
	follow(ctx, func(s *contract.RunStatus) {
		last = s
		sh.Update(s)
	}, "--detail", "all")
	go c.FollowRows(ctx, func(rows []contract.HookView) {
		fyne.Do(func() {
			if ctx.Err() == nil {
				sh.UpdateRows(rows)
			}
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
