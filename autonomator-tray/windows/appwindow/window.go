package appwindow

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
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/stillness"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

func Main(pages map[string]Page) {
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
	if err := run(*dir, w, pages); err != nil {
		log.Fatal(err)
	}
}

var Size = fyne.NewSize(960, 760)

func window(args []string) (tray.Window, error) {
	var w tray.Window
	if len(args) != 1 || json.Unmarshal([]byte(args[0]), &w) != nil {
		return w, errors.New("give the window as JSON")
	}
	if nav.Title(w.Kind) != "" && w.Name == "" || (w.Kind == tray.AutomationWindow || w.Kind == tray.StreamWindow || w.Kind == tray.PageWindow) && w.Name != "" {
		return w, nil
	}
	return w, fmt.Errorf("no window %s", args[0])
}

const lockName = "window"

var ReplaceWait = 3 * time.Second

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

func run(dir string, which tray.Window, pages map[string]Page) error {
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
	ui.PrefersStillness = stillness.Preferred
	a := fyneapp.NewWithID(id + ".windows")
	if icon := appIcon(info.Icons); icon != nil {
		a.SetIcon(icon)
	}
	a.Settings().SetTheme(ui.Theme())
	w := a.NewWindow(info.Name)
	follow := ui.Following(c)
	sh := shell.New(c, w, ui.Background, ui.Later, follow, info.Name, drawnWith(c, pages))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var last *contract.RunStatus
	follow(ctx, func(line []byte) {
		last = cli.ParseStatus(line)
		sh.Update(last)
	}, "status", "--watch", "--detail", "all")
	follow(ctx, func(line []byte) {
		rows, _ := cli.Parse[[]contract.HookView](line)
		sh.UpdateRows(rows)
	}, "automations", "list", "--watch")
	follow(ctx, func(line []byte) {
		if updates, err := cli.Parse[contract.UpdateStatus](line); err == nil {
			sh.UpdateStatus(&updates)
		}
	}, "update", "status", "--watch")
	follow(ctx, func(line []byte) {
		if setup, err := cli.Parse[contract.SetupOutput](line); err == nil {
			sh.UpdateSetup(&setup)
		}
	}, "setup", "--watch")
	go func() {
		for range time.Tick(15 * time.Second) {
			fyne.Do(func() { sh.Update(last) })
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
	sh.Show(which)
	w.ShowAndRun()
	return nil
}
