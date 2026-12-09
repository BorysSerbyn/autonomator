package desktop

import (
	"context"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

const (
	notificationsName  = "org.freedesktop.Notifications"
	notificationsPath  = dbus.ObjectPath("/org/freedesktop/Notifications")
	notificationsIface = "org.freedesktop.Notifications"
)

const callTimeout = 10 * time.Second

type caller interface {
	CallWithContext(ctx context.Context, method string, flags dbus.Flags, args ...any) *dbus.Call
}

func (n *Notifications) call(method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return n.obj.CallWithContext(ctx, notificationsIface+"."+method, 0, args...)
}

type Notifications struct {
	obj     caller
	appName string
	appIcon string

	mu      sync.Mutex
	actions *bool
}

func NewNotifications(conn *dbus.Conn, appName, appIcon string) *Notifications {
	return &Notifications{obj: conn.Object(notificationsName, notificationsPath), appName: appName, appIcon: appIcon}
}

func (n *Notifications) Notify(note tray.Note) (uint32, error) {
	timeout := int32(-1)
	if note.Persistent {
		timeout = 0
	}
	actions := note.Actions
	if actions == nil {
		actions = []string{}
	}
	urgency := byte(1)
	if note.Urgent {
		urgency = 2
	}
	hints := map[string]dbus.Variant{"urgency": dbus.MakeVariant(urgency)}
	var id uint32
	err := n.call("Notify", n.appName, uint32(0), n.appIcon, note.Summary, note.Body, actions, hints, timeout).Store(&id)
	return id, err
}

func (n *Notifications) CanAsk() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.actions == nil {
		var caps []string
		if n.call("GetCapabilities").Store(&caps) != nil {
			return false
		}
		actions := false
		for _, c := range caps {
			actions = actions || c == "actions"
		}
		n.actions = &actions
	}
	return *n.actions
}
