package tray

import (
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var (
	StatusEvery      = time.Minute
	ProgressEvery    = 2 * time.Second
	ProgressFailures = 30
)

type Updates struct {
	cli     cli.CLI
	changed func()

	mu        sync.Mutex
	status    *contract.UpdateStatus
	progress  *contract.UpdateProgress
	following bool
	asking    bool
	running   sync.WaitGroup
}

func NewUpdates(c cli.CLI, changed func()) *Updates {
	return &Updates{cli: c, changed: changed}
}

func (u *Updates) Wait() { u.running.Wait() }

func (u *Updates) Start(stop <-chan struct{}) {
	u.running.Go(func() {
		t := time.NewTicker(StatusEvery)
		defer t.Stop()
		for {
			u.Refresh()
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
	})
}

func (u *Updates) installing() bool {
	if u.progress != nil {
		return u.progress.State == "installing"
	}
	return u.status != nil && u.status.Installing
}

func (u *Updates) MenuItem() MenuItem {
	u.mu.Lock()
	defer u.mu.Unlock()
	text := "Manage Updates…"
	switch {
	case u.installing():
		tag := ""
		if u.progress != nil {
			tag = u.progress.Tag
		}
		if tag == "" && u.status != nil {
			tag = u.status.InstallingTag
		}
		if tag == "" {
			text += " (updating…)"
		} else {
			text += " (updating to " + tag + "…)"
		}
	case u.status != nil && u.status.UpdateAvailable && u.status.Latest != "":
		text += " (" + u.status.Latest + " available)"
	}
	return MenuItem{Text: text, Action: Action{Kind: ShowWindow, Window: Window{Kind: UpdatesWindow}}}
}

func (u *Updates) MenuOpened() { u.running.Go(u.Refresh) }

func (u *Updates) Refresh() {
	u.mu.Lock()
	if u.asking {
		u.mu.Unlock()
		return
	}
	u.asking = true
	u.mu.Unlock()
	answer, err := u.cli.UpdateStatus()
	u.mu.Lock()
	u.asking = false
	if err == nil {
		u.status = &answer
	}
	follow := err == nil && answer.Installing && !u.following
	if follow {
		u.following = true
		u.progress = nil
	}
	u.mu.Unlock()
	if follow {
		u.running.Go(u.follow)
	}
	u.changed()
}

func (u *Updates) follow() {
	for failures := 0; failures < ProgressFailures; {
		p, err := u.cli.UpdateProgress()
		if err != nil {
			failures++
			time.Sleep(ProgressEvery)
			continue
		}
		failures = 0
		u.mu.Lock()
		u.progress = &p
		over := !u.installing()
		u.mu.Unlock()
		u.changed()
		if over {
			break
		}
		time.Sleep(ProgressEvery)
	}
	u.mu.Lock()
	u.following, u.progress = false, nil
	u.mu.Unlock()
	u.Refresh()
}
