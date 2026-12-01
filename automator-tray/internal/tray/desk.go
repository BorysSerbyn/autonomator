package tray

import "sync"

// Note is a desktop notification: the app's name and icon are the
// desktop's (Notifications).
type Note struct {
	Summary string
	Body    string
	// Actions are pairs of an action's key and its label; "default" is a
	// click on the notification itself.
	Actions []string
	// Persistent notes stay until dismissed or acted on; Urgent ones break
	// through do-not-disturb (critical urgency).
	Persistent bool
	Urgent     bool
}

// Notifications is the desktop's notifications service
// (org.freedesktop.Notifications).
type Notifications interface {
	// Notify shows a note and returns its ID.
	Notify(Note) (uint32, error)
	// CanAsk is whether notes can have buttons (the "actions" capability).
	CanAsk() bool
}

// Desk posts notes and hands what's done with them (an action invoked) to
// the one that posted them.
type Desk struct {
	notifications Notifications
	mu            sync.Mutex
	handlers      map[uint32]func(action string)
	// posting counts Notify calls under way, which the lock isn't held
	// across (showing a note can take a second); early keeps the actions
	// invoked meanwhile on notes with no handler yet, for their Post.
	posting int
	early   map[uint32]string
}

// NewDesk posts through n.
func NewDesk(n Notifications) *Desk {
	return &Desk{notifications: n, handlers: map[uint32]func(string){}, early: map[uint32]string{}}
}

// Post shows a note; onAction (if any) gets each of its actions invoked,
// one invoked before Notify returned too.
func (d *Desk) Post(n Note, onAction func(action string)) error {
	d.mu.Lock()
	d.posting++
	d.mu.Unlock()
	id, err := d.notifications.Notify(n)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.posting--
	action, invoked := d.early[id]
	delete(d.early, id)
	if d.posting == 0 {
		clear(d.early) // other apps' notes', or ones without a handler
	}
	if err != nil {
		return err
	}
	if onAction != nil {
		d.handlers[id] = onAction
		if invoked {
			go onAction(action)
		}
	}
	return nil
}

// CanAsk is whether notes can have buttons.
func (d *Desk) CanAsk() bool { return d.notifications.CanAsk() }

// Invoked is an action invoked on note id (the desktop's ActionInvoked).
// Its handler runs on a goroutine of its own (it runs the CLI).
func (d *Desk) Invoked(id uint32, action string) {
	d.mu.Lock()
	h := d.handlers[id]
	if h == nil && d.posting > 0 {
		d.early[id] = action // perhaps a note still being posted
	}
	d.mu.Unlock()
	if h != nil {
		go h(action)
	}
}

// Closed is note id gone (the desktop's NotificationClosed): nothing more
// comes of it.
func (d *Desk) Closed(id uint32) {
	d.mu.Lock()
	delete(d.handlers, id)
	d.mu.Unlock()
}
