package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"fyne.io/systray"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/app"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/desktop"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

const AppIcon = "app.png"

func main() {
	log.SetFlags(0)
	log.SetPrefix("autonomator-tray: ")
	dir := flag.String("app", "", "the app's share folder, holding install.env and the tray's icons (default: found beside the tray)")
	open := flag.Bool("open", false, "open the app: have the running tray open its window (Setup or Settings), or start as the tray and open it")
	flag.Parse()
	if err := run(*dir, *open); err != nil {
		log.Fatal(err)
	}
}

func run(dir string, open bool) error {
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
	icons := map[tray.Frame][]byte{}
	for _, f := range tray.Frames() {
		if icons[f], err = os.ReadFile(filepath.Join(info.Icons, f.File())); err != nil {
			return fmt.Errorf("the tray's icons: %w", err)
		}
	}
	session, err := desktop.Connect()
	if err != nil {
		return err
	}
	name := desktop.BusName(info.BundleID)
	if open && session.AskOpen(name) == nil {
		return nil
	}
	openLog(info)
	log.Printf("%s %s: started (pid %d)", info.Name, info.Version, os.Getpid())
	icon := url.URL{Scheme: "file", Path: filepath.Join(info.Icons, AppIcon)}
	notifications := desktop.NewNotifications(session.Conn, info.Name, icon.String())

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer cancel()
	menuDots, err := dots(func(png []byte) ([]byte, error) { return png, nil })
	if err != nil {
		return err
	}
	v := &view{icons: icons, dots: menuDots, label: desktop.Label}
	t := tray.New(info, v, notifications, tray.OpenWindow, systray.Quit)
	v.choose = t.Choose
	if err := session.Listen(desktop.Events{Invoked: t.Desk().Invoked, Closed: t.Desk().Closed, Lost: systray.Quit, Gone: systray.Quit}); err != nil {
		return err
	}
	if err := session.Serve(name, t.OpenApp); err != nil {
		return err
	}
	if err := session.Claim(name); err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		systray.Quit()
	}()
	systray.SetTitle(info.Name)
	systray.SetTooltip(info.Name)
	systray.SetIcon(icons[tray.Frame{Light: tray.Red}])
	systray.Run(func() {
		go t.Run(ctx)
		if open {
			go t.OpenApp()
		}
		go func() {
			for range systray.TrayOpenedCh {
				t.MenuOpened()
			}
		}()
	}, cancel)
	return nil
}
