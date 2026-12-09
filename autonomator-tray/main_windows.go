package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"fyne.io/systray"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/app"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/desktop"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/winshell"
)

const AppIcon = "app.png"

const takeoverWait = 10 * time.Second

func main() {
	log.SetFlags(0)
	log.SetPrefix("autonomator-tray: ")
	dir := flag.String("app", "", "the app's share folder, holding install.env and the tray's icons (default: found beside the tray)")
	open := flag.Bool("open", false, "open the app: have the running tray open its window (Setup or Settings), or start as the tray and open it")
	activate := flag.String("activate", "", "a toast's click or button (its URL): handed to the running tray")
	flag.Parse()
	if err := run(*dir, *open, *activate); err != nil {
		log.Fatal(err)
	}
}

func run(dir string, open bool, activate string) error {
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
	folder, err := winshell.Folder(info.BundleID)
	if err != nil {
		return err
	}
	lock, err := winshell.Lock(folder)
	switch {
	case errors.Is(err, winshell.ErrHeld) && activate != "":
		return winshell.Send(folder, "activate "+activate)
	case errors.Is(err, winshell.ErrHeld) && open:
		if winshell.Send(folder, "open") == nil {
			return nil
		}
		lock, err = winshell.WaitLock(folder, takeoverWait)
	case errors.Is(err, winshell.ErrHeld):
		_ = winshell.Send(folder, "quit")
		lock, err = winshell.WaitLock(folder, takeoverWait)
	case err == nil && activate != "":
		_ = lock.Close()
		return nil
	}
	if err != nil {
		return fmt.Errorf("taking over from the running tray: %w", err)
	}
	defer func() { _ = lock.Close() }()

	icons := map[tray.Frame][]byte{}
	for _, f := range tray.Frames() {
		png, err := os.ReadFile(filepath.Join(info.Icons, f.File()))
		if err != nil {
			return fmt.Errorf("the tray's icons: %w", err)
		}
		if icons[f], err = winshell.ICO(png); err != nil {
			return fmt.Errorf("the tray's icon %s: %w", f.File(), err)
		}
	}
	openLog(info)
	log.Printf("%s %s: started (pid %d)", info.Name, info.Version, os.Getpid())
	aumid := info.BundleID
	if info.URLScheme == "" {
		return fmt.Errorf("%s's install.env names no URL_SCHEME (its notifications' clicks)", info.Name)
	}
	if err := winshell.Register(aumid, info.Name, filepath.Join(info.Icons, AppIcon), info.URLScheme, exe); err != nil {
		log.Printf("registering its notifications: %v", err)
	}
	toasts := &winshell.Toasts{AUMID: aumid, Scheme: info.URLScheme}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	v := &view{icons: icons, dots: map[string][]byte{}, label: winshell.MenuLabel}
	for h := range desktop.Colours {
		if v.dots[h], err = winshell.ICO(desktop.Dot(h)); err != nil {
			return err
		}
	}
	t := tray.New(info, v, toasts, tray.OpenWindow, systray.Quit)
	v.choose = t.Choose
	toasts.Gone = t.Desk().Closed
	ln, err := winshell.Serve(folder, func(msg string) {
		verb, arg, _ := strings.Cut(msg, " ")
		switch verb {
		case "open":
			t.OpenApp()
		case "quit":
			systray.Quit()
		case "activate":
			if id, action, ok := winshell.ParseActivation(info.URLScheme, arg); ok {
				t.Desk().Invoked(id, action)
				t.Desk().Closed(id)
			}
		}
	})
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	go func() {
		<-ctx.Done()
		systray.Quit()
	}()
	systray.Run(func() {
		systray.SetTooltip(info.Name)
		systray.SetIcon(icons[tray.Frame{Light: tray.Red}])
		go t.Run(ctx)
		if open {
			go t.OpenApp()
		}
	}, cancel)
	return nil
}
