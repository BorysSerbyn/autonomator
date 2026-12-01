package winshell

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/BorysSerbyn/process-automator/automator-tray/internal/tray"
)

// Folder is the tray's own folder: its lock and socket, in
// %LOCALAPPDATA%\<bundle ID>.
func Folder(bundleID string) (string, error) {
	base, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, bundleID)
	return dir, os.MkdirAll(dir, 0o700)
}

// ErrHeld is Lock's error when another tray holds the lock.
var ErrHeld = errors.New("another tray is running")

// Lock makes this the app's one tray while the returned file stays open
// (it's closed, and the lock dropped, when the process ends).
func Lock(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, "tray.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	ol := &windows.Overlapped{}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrHeld
		}
		return nil, err
	}
	return f, nil
}

// WaitLock takes the lock, waiting up to wait for the tray holding it to go.
func WaitLock(dir string, wait time.Duration) (*os.File, error) {
	deadline := time.Now().Add(wait)
	for {
		f, err := Lock(dir)
		if !errors.Is(err, ErrHeld) || time.Now().After(deadline) {
			return f, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func socketPath(dir string) string { return filepath.Join(dir, "tray.sock") }

// Send asks the running tray to do something (one line: open, quit,
// activate <url>).
func Send(dir, msg string) error {
	c, err := net.DialTimeout("unix", socketPath(dir), 2*time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	_, err = fmt.Fprintln(c, msg)
	return err
}

// Serve hands each line sent (Send) to handle, until the listener closes.
// Holding the lock, a socket left by a tray that crashed is this one's to
// replace.
func Serve(dir string, handle func(msg string)) (net.Listener, error) {
	_ = os.Remove(socketPath(dir))
	ln, err := net.Listen("unix", socketPath(dir))
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				if line, err := bufio.NewReader(c).ReadString('\n'); err == nil {
					handle(strings.TrimSpace(line))
				}
			}()
		}
	}()
	return ln, nil
}

// Register makes toasts work for the app and come back to the tray at exe:
// its AppUserModelID (name and icon, as toasts show them) and the URL scheme
// their clicks and buttons open (automator-tray --activate <url>). The
// installer removes both. Written at each start, so they name the tray
// installed now.
func Register(aumid, name, icon, scheme, exe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+aumid, registry.SET_VALUE)
	if err != nil {
		return err
	}
	err = errors.Join(k.SetStringValue("DisplayName", name), k.SetStringValue("IconUri", icon))
	_ = k.Close()
	if err != nil {
		return err
	}
	k, _, err = registry.CreateKey(registry.CURRENT_USER, `Software\Classes\`+scheme, registry.SET_VALUE)
	if err != nil {
		return err
	}
	err = errors.Join(k.SetStringValue("", "URL:"+name+" notifications"), k.SetStringValue("URL Protocol", ""))
	_ = k.Close()
	if err != nil {
		return err
	}
	k, _, err = registry.CreateKey(registry.CURRENT_USER, `Software\Classes\`+scheme+`\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	return k.SetStringValue("", `"`+exe+`" --activate "%1"`)
}

// Toasts posts the tray's notes as toasts, as the app (its AppUserModelID).
// Windows' toast API is WinRT, which PowerShell reaches with no code of the
// tray's own: each toast is a short PowerShell run with no window.
type Toasts struct {
	AUMID, Scheme string

	mu   sync.Mutex
	next uint32
}

// Notify shows a note as a toast and returns its ID.
func (t *Toasts) Notify(n tray.Note) (uint32, error) {
	t.mu.Lock()
	t.next++
	id := t.next
	t.mu.Unlock()
	content := Toast{Title: n.Summary, Body: n.Body, Actions: n.Actions, Persistent: n.Persistent}.XML(t.Scheme, id)
	script := `$ErrorActionPreference = 'Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$x = New-Object Windows.Data.Xml.Dom.XmlDocument
$x.LoadXml('` + strings.ReplaceAll(content, "'", "''") + `')
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('` + strings.ReplaceAll(t.AUMID, "'", "''") + `').Show((New-Object Windows.UI.Notifications.ToastNotification $x))`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encode(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("showing a toast: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return id, nil
}

// CanAsk is whether toasts can have buttons: they can.
func (t *Toasts) CanAsk() bool { return true }

// encode is a script as -EncodedCommand takes it: UTF-16LE, base64.
func encode(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}
