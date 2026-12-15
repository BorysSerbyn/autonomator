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

func (u *Updates) MenuItem() MenuItem {
	u.mu.Lock()
	defer u.mu.Unlock()
	text := "Manage Updates…"
	if u.status != nil && u.status.Note != "" {
		text += " (" + u.status.Note + ")"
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
	follow := err == nil && answer.Progress.State == "installing" && !u.following
	u.following = u.following || follow
	u.mu.Unlock()
	if follow {
		u.running.Go(u.follow)
	}
	u.changed()
}

func (u *Updates) follow() {
	for failures := 0; failures < ProgressFailures; {
		time.Sleep(ProgressEvery)
		answer, err := u.cli.UpdateStatus()
		if err != nil {
			failures++
			continue
		}
		failures = 0
		u.mu.Lock()
		u.status = &answer
		u.mu.Unlock()
		u.changed()
		if answer.Progress.State != "installing" {
			break
		}
	}
	u.mu.Lock()
	u.following = false
	u.mu.Unlock()
}
