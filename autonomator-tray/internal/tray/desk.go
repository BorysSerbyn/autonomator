package tray

import "sync"

type Note struct {
	Summary    string
	Body       string
	Actions    []string
	Persistent bool
	Urgent     bool
}

type Notifications interface {
	Notify(Note) (uint32, error)
	CanAsk() bool
}

type Desk struct {
	notifications Notifications
	mu            sync.Mutex
	handlers      map[uint32]func(action string)
	posting       int
	early         map[uint32]string
}

func NewDesk(n Notifications) *Desk {
	return &Desk{notifications: n, handlers: map[uint32]func(string){}, early: map[uint32]string{}}
}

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
		clear(d.early)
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

func (d *Desk) CanAsk() bool { return d.notifications.CanAsk() }

func (d *Desk) Invoked(id uint32, action string) {
	d.mu.Lock()
	h := d.handlers[id]
	if h == nil && d.posting > 0 {
		d.early[id] = action
	}
	d.mu.Unlock()
	if h != nil {
		go h(action)
	}
}

func (d *Desk) Closed(id uint32) {
	d.mu.Lock()
	delete(d.handlers, id)
	d.mu.Unlock()
}
