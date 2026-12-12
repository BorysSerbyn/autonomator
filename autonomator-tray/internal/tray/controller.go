package tray

import (
	"context"
	"errors"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/app"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type View interface {
	SetIcon(Frame)
	SetMenu([]MenuItem)
}

var RefreshEvery = 15 * time.Second

type Tray struct {
	info       app.Info
	cli        cli.CLI
	view       View
	desk       *Desk
	openWindow func(cliPath string, w Window) error
	openURL    func(string) error
	quit       func()
	now        func() time.Time

	notifier *Notifier
	updates  *Updates

	mu        sync.Mutex
	status    *contract.RunStatus
	remote    Remote
	rows      string
	pulse     bool
	pulsing   chan struct{}
	shownIcon *Frame
	shownMenu []MenuItem
}

func New(info app.Info, view View, notifications Notifications, openWindow func(string, Window) error, quit func()) *Tray {
	t := &Tray{
		info: info, cli: cli.CLI{Path: info.CLI, Command: info.Command}, view: view, desk: NewDesk(notifications),
		openWindow: openWindow, quit: quit, now: time.Now, openURL: OpenURL,
	}
	t.notifier = NewNotifier(t.cli, t.desk, t.showClick, t.Alert)
	t.updates = NewUpdates(t.cli, t.render)
	return t
}

func (t *Tray) Desk() *Desk { return t.desk }

func (t *Tray) Run(ctx context.Context) {
	var started sync.WaitGroup
	defer started.Wait()
	started.Go(t.startScheduler)
	started.Go(t.offerTemplateUpdates)
	t.render()
	t.updates.Start(ctx.Done())
	started.Go(func() { t.cli.Follow(ctx, t.Show) })
	tick := time.NewTicker(RefreshEvery)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			t.setPulsing(false)
			return
		case <-tick.C:
			t.render()
			if n%4 == 0 {
				t.notifier.Deliver()
			}
		}
	}
}

func (t *Tray) Show(s *contract.RunStatus) {
	t.mu.Lock()
	changed := !sameStatus(t.status, s)
	t.status = s
	rows := remoteRows(s)
	reread := s != nil && rows != t.rows
	if reread {
		t.rows = rows
	}
	t.mu.Unlock()
	if reread {
		go t.readRemote(rows)
	}
	t.render()
	if changed {
		t.notifier.Deliver()
	}
}

func remoteRows(s *contract.RunStatus) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	for _, r := range s.Remotes {
		fmt.Fprintf(&b, "%s %s %d\n", r.Name, r.State, r.RowsRevision)
	}
	return b.String()
}

func (t *Tray) readRemote(rows string) {
	var remote Remote
	if rows != "" {
		routines, _ := t.cli.Routines()
		hooks, _ := t.cli.Hooks()
		remote.Routines = slices.DeleteFunc(routines, func(r contract.HookView) bool { return r.Remote == "" })
		remote.Hooks = slices.DeleteFunc(hooks, func(h contract.HookView) bool { return h.Remote == "" })
	}
	t.mu.Lock()
	if t.rows == rows {
		t.remote = remote
	}
	t.mu.Unlock()
	t.render()
}

func sameStatus(a, b *contract.RunStatus) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	x.ValidUntil, y.ValidUntil = nil, nil
	return reflect.DeepEqual(x, y)
}

func (t *Tray) MenuOpened() { t.updates.MenuOpened() }

func (t *Tray) render() {
	t.mu.Lock()
	defer t.mu.Unlock()
	update := t.updates.MenuItem()
	now := t.now()
	t.setPulsingLocked(Pulsing(t.status, now))
	frame := FrameFor(t.status, now, t.pulse)
	if t.shownIcon == nil || *t.shownIcon != frame {
		t.view.SetIcon(frame)
		t.shownIcon = &frame
	}
	menu := Menu(t.info.Name, t.info.Version, t.status, now, t.pulse, update, t.remote)
	if !reflect.DeepEqual(menu, t.shownMenu) {
		t.view.SetMenu(menu)
		t.shownMenu = menu
	}
}

func (t *Tray) setPulsing(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.setPulsingLocked(on)
}

func (t *Tray) setPulsingLocked(on bool) {
	switch {
	case on && t.pulsing == nil:
		stop := make(chan struct{})
		t.pulsing = stop
		go func() {
			tick := time.NewTicker(PulseInterval)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					t.mu.Lock()
					select {
					case <-stop:
						t.mu.Unlock()
						return
					default:
					}
					t.pulse = !t.pulse
					t.mu.Unlock()
					t.render()
				}
			}
		}()
	case !on && t.pulsing != nil:
		close(t.pulsing)
		t.pulsing, t.pulse = nil, false
	}
}

func (t *Tray) Choose(a Action) {
	switch a.Kind {
	case ShowWindow:
		t.open(a.Window)
	case Quit:
		go t.quitApp()
	}
}

func (t *Tray) startScheduler() {
	if _, err := t.cli.StartScheduler(); err != nil {
		log.Printf("couldn't start the scheduler: %v", err)
	}
}

func (t *Tray) offerTemplateUpdates() {
	ups, err := t.cli.TemplateUpdates()
	if err != nil {
		log.Printf("couldn't read template updates: %v", err)
		return
	}
	if len(ups) > 0 {
		log.Printf("%d template update(s) to offer", len(ups))
		t.open(Window{Kind: TemplateUpdatesWindow})
	}
}

func (t *Tray) quitApp() {
	if _, err := t.cli.StopApp(); err != nil {
		log.Printf("Quit: couldn't stop the scheduler: %v", err)
		t.Alert("Couldn't stop the scheduler", err.Error())
	}
	t.quit()
}

func (t *Tray) OpenApp() {
	t.startScheduler()
	var status *contract.RunStatus
	if s, err := t.cli.Status(); err == nil {
		status = &s
	} else {
		log.Printf("opening the app: the status: %v", err)
	}
	t.open(ReopenWindow(status))
}

func (t *Tray) open(w Window) {
	err := t.openWindow(t.info.CLI, w)
	switch {
	case errors.Is(err, ErrNoTerminal):
		t.Alert("No terminal to open it in",
			"Run `"+t.info.Command+" "+strings.Join(w.Command(), " ")+"` in a terminal. ("+err.Error()+")")
	case err != nil:
		t.Alert("Couldn't open it", err.Error())
	}
}

func (t *Tray) openRun(id string) {
	if err := t.cli.OpenRun(id); err != nil {
		t.Alert("Couldn't open the run", err.Error())
	}
}

func (t *Tray) showClick(click contract.ClickOutput) {
	if click.Action == "open-url" && click.URL != "" {
		if err := t.openURL(click.URL); err != nil {
			t.Alert("Couldn't open the link", err.Error())
		}
		return
	}
	if click.Action == "show-run" && click.Run+click.Routine != "" {
		switch {
		case click.Routine == "":
			t.openRun(click.Run)
		case click.Hook:
			t.open(Window{Kind: HookWindow, Routine: click.Routine, Run: click.Run, Gaps: click.Gaps})
		default:
			t.open(Window{Kind: RoutineWindow, Routine: click.Routine, Run: click.Run, Gaps: click.Gaps})
		}
		return
	}
	if click.Action == "show-stream" && click.Stream != "" {
		t.open(Window{Kind: StreamWindow, Routine: click.Stream})
		return
	}
	if click.Action == "show-updates" {
		t.open(Window{Kind: UpdatesWindow})
		return
	}
	if click.Action == "show-setup" {
		t.open(Window{Kind: SetupWindow})
		return
	}
	t.open(Window{Kind: RoutinesWindow})
}

func (t *Tray) Alert(title, text string) {
	_ = t.desk.Post(Note{Summary: title, Body: text}, nil)
}

func OpenURL(url string) error { return openURL(url) }
