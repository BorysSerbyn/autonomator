package desktop

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/godbus/dbus/v5"
)

type Session struct {
	Conn *dbus.Conn
}

func Connect() (*Session, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("no D-Bus session bus (the tray needs a desktop session): %w", err)
	}
	return &Session{Conn: conn}, nil
}

var busNamePart = regexp.MustCompile(`^[A-Za-z_-][A-Za-z0-9_-]*$`)

func BusName(bundleID string) string {
	name := bundleID + ".Tray"
	for _, part := range strings.Split(name, ".") {
		if !busNamePart.MatchString(part) {
			return ""
		}
	}
	return name
}

func (s *Session) Claim(name string) error {
	if name == "" {
		return nil
	}
	reply, err := s.Conn.RequestName(name, dbus.NameFlagAllowReplacement|dbus.NameFlagReplaceExisting|dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner && reply != dbus.RequestNameReplyAlreadyOwner {
		return fmt.Errorf("%s is taken by a tray that won't let go", name)
	}
	return nil
}

type Events struct {
	Invoked func(id uint32, action string)
	Closed  func(id uint32)
	Lost    func()
	Gone    func()
}

func (s *Session) Listen(ev Events) error {
	for _, member := range []string{"ActionInvoked", "NotificationClosed"} {
		if err := s.Conn.AddMatchSignal(
			dbus.WithMatchObjectPath(notificationsPath),
			dbus.WithMatchInterface(notificationsIface),
			dbus.WithMatchMember(member),
		); err != nil {
			return err
		}
	}
	ch := make(chan *dbus.Signal, 16)
	s.Conn.Signal(ch)
	go Dispatch(ch, ev)
	return nil
}

func Dispatch(ch <-chan *dbus.Signal, ev Events) {
	defer func() {
		if ev.Gone != nil {
			ev.Gone()
		}
	}()
	for sig := range ch {
		switch sig.Name {
		case notificationsIface + ".ActionInvoked":
			if len(sig.Body) == 2 {
				id, ok1 := sig.Body[0].(uint32)
				action, ok2 := sig.Body[1].(string)
				if ok1 && ok2 && ev.Invoked != nil {
					ev.Invoked(id, action)
				}
			}
		case notificationsIface + ".NotificationClosed":
			if len(sig.Body) >= 1 {
				if id, ok := sig.Body[0].(uint32); ok && ev.Closed != nil {
					ev.Closed(id)
				}
			}
		case "org.freedesktop.DBus.NameLost":
			if ev.Lost != nil {
				ev.Lost()
			}
		}
	}
}

func objectPath(name string) dbus.ObjectPath {
	return dbus.ObjectPath("/" + strings.ReplaceAll(interfaceName(name), ".", "/"))
}

func interfaceName(busName string) string { return strings.ReplaceAll(busName, "-", "_") }

type opener struct{ open func() }

func (o opener) Open() *dbus.Error {
	go o.open()
	return nil
}

func (s *Session) Serve(name string, open func()) error {
	if name == "" {
		return nil
	}
	return s.Conn.Export(opener{open: open}, objectPath(name), interfaceName(name))
}

func (s *Session) AskOpen(name string) error {
	if name == "" {
		return fmt.Errorf("no bus name to ask a running tray at")
	}
	return askOpen(s.Conn.Object(name, objectPath(name)), name)
}

func askOpen(obj caller, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return obj.CallWithContext(ctx, interfaceName(name)+".Open", dbus.FlagNoAutoStart).Err
}
