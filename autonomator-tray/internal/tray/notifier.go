package tray

import (
	"sync"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Notifier struct {
	cli   cli.CLI
	desk  *Desk
	show  func(contract.ClickOutput)
	alert func(title, text string)

	mu     sync.Mutex
	posted map[string]bool
	asking bool
	asked  sync.WaitGroup
}

func NewNotifier(c cli.CLI, desk *Desk, show func(contract.ClickOutput), alert func(title, text string)) *Notifier {
	return &Notifier{cli: c, desk: desk, show: show, alert: alert, posted: map[string]bool{}}
}

func (n *Notifier) Deliver() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.asking {
		return
	}
	n.asking = true
	n.asked.Add(1)
	go func() {
		defer n.asked.Done()
		n.deliver()
	}()
}

func (n *Notifier) Wait() { n.asked.Wait() }

func (n *Notifier) deliver() {
	pending, err := n.cli.PendingNotifications()
	n.mu.Lock()
	n.asking = false
	var fresh []contract.ListedNotification
	if err == nil {
		still := map[string]bool{}
		for _, note := range pending {
			still[note.ID] = true
		}
		for id := range n.posted {
			if !still[id] {
				delete(n.posted, id)
			}
		}
	}
	for _, note := range pending {
		if err == nil && !n.posted[note.ID] {
			n.posted[note.ID] = true
			fresh = append(fresh, note)
		}
	}
	n.mu.Unlock()
	var delivered []string
	for _, note := range fresh {
		id := note.ID
		posted := Note{Summary: cli.DisplayTitle(note), Body: note.Body, Actions: []string{"default", "Open"}, Urgent: note.Urgent}
		if note.Waiting {
			posted.Actions = append(posted.Actions, "acknowledge", "Acknowledge")
			posted.Persistent = true
		}
		err := n.desk.Post(posted, func(action string) {
			switch action {
			case "default":
				n.open(id)
			case "acknowledge":
				if err := n.cli.Acknowledge(id); err != nil {
					n.alert("Couldn't acknowledge it", err.Error())
				}
			}
		})
		if err != nil {
			n.mu.Lock()
			delete(n.posted, id)
			n.mu.Unlock()
			continue
		}
		delivered = append(delivered, id)
	}
	if len(delivered) > 0 {
		_ = n.cli.MarkDelivered(delivered)
	}
}

func (n *Notifier) open(id string) {
	click, err := n.cli.OpenNotification(id)
	if err != nil {
		n.alert("Couldn't open the notification", err.Error())
		return
	}
	n.show(click)
}
