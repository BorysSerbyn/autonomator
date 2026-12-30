package tray

import (
	"context"
	"log"
	"reflect"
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
	openWindow func(cliPath string, w Window, failed func(error)) error
	openURL    func(string) error
	quit       func()
	now        func() time.Time

	notifier *Notifier

	mu        sync.Mutex
	status    *contract.RunStatus
	rows      []contract.HookView
	pages     []contract.Page
	pagesRead bool
	updates   *contract.UpdateStatus
	pulse     bool
	pulsing   chan struct{}
	shownIcon *Frame
	shownMenu []MenuItem
}

func New(info app.Info, view View, notifications Notifications, openWindow func(string, Window, func(error)) error, quit func()) *Tray {
	t := &Tray{
		info: info, cli: cli.CLI{Path: info.CLI, Command: info.Command}, view: view, desk: NewDesk(notifications),
		openWindow: openWindow, quit: quit, now: time.Now, openURL: OpenURL,
	}
	t.notifier = NewNotifier(t.cli, t.desk, t.showClick, t.Alert)
	return t
}

func (t *Tray) Desk() *Desk { return t.desk }

func (t *Tray) Run(ctx context.Context) {
	var started sync.WaitGroup
	defer started.Wait()
	started.Go(t.startDaemon)
	started.Go(t.offerTemplateUpdates)
	started.Go(t.readPages)
	t.render()
	follow := func(on func(line []byte), args ...string) {
		started.Go(func() { t.cli.Follow(ctx, on, args...) })
	}
	follow(func(line []byte) { t.Show(cli.ParseStatus(line)) }, "status", "--watch", "--detail", "all")
	follow(func(line []byte) {
		rows, _ := cli.Parse[[]contract.HookView](line)
		t.ShowRows(rows)
	}, "automations", "list", "--watch")
	follow(func(line []byte) {
		if pending, err := cli.Parse[[]contract.ListedNotification](line); err == nil {
			t.notifier.Deliver(pending)
		}
	}, "notifications", "list", "--watch", "--pending")
	follow(func(line []byte) {
		if updates, err := cli.Parse[contract.UpdateStatus](line); err == nil {
			t.ShowUpdates(&updates)
		}
	}, "update", "status", "--watch")
	tick := time.NewTicker(RefreshEvery)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			t.setPulsing(false)
			return
		case <-tick.C:
			if !t.knowsPages() {
				started.Go(t.readPages)
			}
			t.render()
			if n%4 == 0 {
				started.Go(t.notifier.TryAgain)
			}
		}
	}
}

func (t *Tray) Show(s *contract.RunStatus) {
	t.mu.Lock()
	t.status = s
	if s != nil && s.ValidUntil != nil {
		t.pages, t.pagesRead = s.Pages, true
	}
	t.mu.Unlock()
	t.render()
}

func (t *Tray) ShowRows(rows []contract.HookView) {
	t.mu.Lock()
	t.rows = rows
	t.mu.Unlock()
	t.render()
}

func (t *Tray) ShowUpdates(s *contract.UpdateStatus) {
	t.mu.Lock()
	t.updates = s
	t.mu.Unlock()
	t.render()
}

func (t *Tray) render() {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	t.setPulsingLocked(Pulsing(t.status, now))
	frame := FrameFor(t.status, now, t.pulse)
	if t.shownIcon == nil || *t.shownIcon != frame {
		t.view.SetIcon(frame)
		t.shownIcon = &frame
	}
	menu := Menu(t.info.Name, t.info.Version, t.status, t.rows, t.pages, now, t.pulse, updatesItem(t.updates))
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
	case OpenLink:
		if err := t.openURL(a.URL); err != nil {
			t.Alert("Couldn't open the link", err.Error())
		}
	case Quit:
		go t.quitApp()
	}
}

func (t *Tray) startDaemon() {
	if _, err := t.cli.LoginItemsStart(); err != nil {
		log.Printf("couldn't start the daemon: %v", err)
	}
}

func (t *Tray) offerTemplateUpdates() {
	ups, err := t.cli.TemplatesOutdated(cli.TemplatesOutdatedFlags{})
	if err != nil {
		log.Printf("couldn't read template updates: %v", err)
		return
	}
	if len(ups) > 0 {
		log.Printf("%d template update(s) to offer", len(ups))
		t.open(Window{Kind: TemplateUpdatesWindow})
	}
}

func (t *Tray) knowsPages() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pagesRead
}

func (t *Tray) readPages() {
	paths, err := t.cli.Paths()
	if err != nil {
		log.Printf("the menu goes without the app's own pages: %v", err)
		return
	}
	t.mu.Lock()
	t.pages, t.pagesRead = paths.Pages, true
	t.mu.Unlock()
	t.render()
}

func (t *Tray) quitApp() {
	if _, err := t.cli.LoginItemsStop(); err != nil {
		log.Printf("Quit: couldn't stop the daemon: %v", err)
		t.Alert("Couldn't stop the daemon", err.Error())
	}
	t.quit()
}

func (t *Tray) OpenApp() {
	t.startDaemon()
	var open contract.RunStatusTarget
	if s, err := t.cli.Setup(cli.SetupFlags{}); err == nil {
		open = s.Open
	} else {
		log.Printf("opening the app: setup: %v", err)
	}
	t.Choose(Target(open))
}

func (t *Tray) open(w Window) {
	failed := func(err error) {
		t.Alert("Couldn't open the window", err.Error()+". `"+t.info.Command+"` still works in a terminal.")
	}
	if err := t.openWindow(t.info.CLI, w, failed); err != nil {
		log.Printf("the %s window: %v", w.Kind, err)
		failed(err)
	}
}

func (t *Tray) showClick(click contract.ClickOutput) { t.Choose(Target(click.RunStatusTarget)) }

func (t *Tray) Alert(title, text string) {
	_ = t.desk.Post(Note{Summary: title, Body: text}, nil)
}

func OpenURL(url string) error { return openURL(url) }
