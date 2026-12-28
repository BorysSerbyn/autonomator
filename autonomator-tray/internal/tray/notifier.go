package tray

import (
	"log"
	"slices"
	"sync"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Notifier struct {
	cli   cli.CLI
	desk  *Desk
	show  func(contract.ClickOutput)
	alert func(title, text string)

	mu      sync.Mutex
	pending []contract.ListedNotification
	unshown map[string]bool
}

func NewNotifier(c cli.CLI, desk *Desk, show func(contract.ClickOutput), alert func(title, text string)) *Notifier {
	return &Notifier{cli: c, desk: desk, show: show, alert: alert, unshown: map[string]bool{}}
}

func (n *Notifier) Deliver(pending []contract.ListedNotification) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pending = pending
	n.deliver(func(id string) bool { return !n.unshown[id] })
}

func (n *Notifier) TryAgain() {
	n.mu.Lock()
	defer n.mu.Unlock()
	again := n.unshown
	n.unshown = map[string]bool{}
	n.deliver(func(id string) bool { return again[id] })
}

func (n *Notifier) deliver(wanted func(id string) bool) {
	var ids []string
	for _, note := range n.pending {
		if wanted(note.ID) {
			ids = append(ids, note.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	mine, err := n.cli.NotificationsDelivered(ids, cli.NotificationsDeliveredFlags{})
	if err != nil {
		n.leave(ids)
		return
	}
	var failed []string
	for _, note := range n.pending {
		if slices.Contains(mine.Delivered, note.ID) && n.post(note) != nil {
			failed = append(failed, note.ID)
		}
	}
	if len(failed) > 0 {
		n.leave(failed)
		if _, err := n.cli.NotificationsDelivered(failed, cli.NotificationsDeliveredFlags{Undo: true}); err != nil {
			log.Printf("%d notifications weren't shown, and won't be: %v", len(failed), err)
		}
	}
}

func (n *Notifier) leave(ids []string) {
	for _, id := range ids {
		n.unshown[id] = true
	}
}

func (n *Notifier) post(note contract.ListedNotification) error {
	id := note.ID
	posted := Note{Summary: cli.DisplayTitle(note), Body: note.Body, Actions: []string{"default", "Open"}, Urgent: note.Urgent}
	if note.Waiting {
		posted.Actions = append(posted.Actions, "acknowledge", "Acknowledge")
		posted.Persistent = true
	}
	return n.desk.Post(posted, func(action string) {
		switch action {
		case "default":
			n.open(id)
		case "acknowledge":
			if _, err := n.cli.NotificationsAck([]string{id}, cli.NotificationsAckFlags{}); err != nil {
				n.alert("Couldn't acknowledge it", err.Error())
			}
		}
	})
}

func (n *Notifier) open(id string) {
	click, err := n.cli.NotificationsOpen(id)
	if err != nil {
		n.alert("Couldn't open the notification", err.Error())
		return
	}
	n.show(click)
}
