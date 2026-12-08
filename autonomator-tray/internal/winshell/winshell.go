// Package winshell is what the tray needs of Windows' shell, as
// internal/desktop is what it needs of a Linux desktop: notifications
// (toasts, their buttons and clicks coming back through a URL scheme the
// installer registers), one tray at a time (a lock), and asking the running
// tray to do something (a Unix socket, which Windows 10 1803 and later have).
// Its Windows calls are in winshell_windows.go; the rest is plain data.
package winshell

import (
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Toast is a notification as Windows shows one.
type Toast struct {
	Title, Body string
	// Actions are pairs of an action's key and its label; "default" is a
	// click on the toast itself, the others its buttons.
	Actions []string
	// Persistent toasts stay until dismissed or acted on.
	Persistent bool
}

// ActivationURL is what a toast's click or button opens: scheme:<id>/<action>,
// handed to the tray (autonomator-tray --activate <url>).
func ActivationURL(scheme string, id uint32, action string) string {
	return scheme + ":" + strconv.FormatUint(uint64(id), 10) + "/" + url.PathEscape(action)
}

// ParseActivation reads an ActivationURL back: the toast's ID and the action.
func ParseActivation(scheme, raw string) (id uint32, action string, ok bool) {
	rest, found := strings.CutPrefix(raw, scheme+":")
	if !found {
		return 0, "", false
	}
	n, a, found := strings.Cut(strings.TrimRight(rest, "/"), "/")
	if !found {
		return 0, "", false
	}
	v, err := strconv.ParseUint(n, 10, 32)
	if err != nil {
		return 0, "", false
	}
	if action, err = url.PathUnescape(a); err != nil || action == "" {
		return 0, "", false
	}
	return uint32(v), action, true
}

// XML is the toast's content (Windows' toast schema), its click and buttons
// opening their ActivationURLs.
func (t Toast) XML(scheme string, id uint32) string {
	var b strings.Builder
	attr := func(name, value string) {
		b.WriteString(" " + name + `="`)
		_ = xml.EscapeText(&b, []byte(value))
		b.WriteString(`"`)
	}
	b.WriteString("<toast")
	buttons := 0
	for i := 0; i+1 < len(t.Actions); i += 2 {
		if t.Actions[i] == "default" {
			attr("activationType", "protocol")
			attr("launch", ActivationURL(scheme, id, "default"))
		} else {
			buttons++
		}
	}
	if t.Persistent {
		if buttons > 0 {
			attr("scenario", "reminder") // stays until acted on or dismissed
		} else {
			attr("duration", "long")
		}
	}
	b.WriteString("><visual><binding template=\"ToastGeneric\"><text>")
	_ = xml.EscapeText(&b, []byte(t.Title))
	b.WriteString("</text>")
	if t.Body != "" {
		b.WriteString("<text>")
		_ = xml.EscapeText(&b, []byte(t.Body))
		b.WriteString("</text>")
	}
	b.WriteString("</binding></visual>")
	if buttons > 0 {
		b.WriteString("<actions>")
		for i := 0; i+1 < len(t.Actions); i += 2 {
			if t.Actions[i] == "default" {
				continue
			}
			b.WriteString("<action")
			attr("content", t.Actions[i+1])
			attr("activationType", "protocol")
			attr("arguments", ActivationURL(scheme, id, t.Actions[i]))
			b.WriteString("/>")
		}
		b.WriteString("</actions>")
	}
	b.WriteString("</toast>")
	return b.String()
}

// KeptToasts is how many of an app's toasts Windows' notification center
// keeps: an older one is gone, and can't be clicked any more.
const KeptToasts = 20

// ToastScript shows a toast through Windows' WinRT toast API, run by
// PowerShell. Its content (Toast.XML) and the app's AppUserModelID come from
// the environment (ToastEnv), never written into the script: a note's text
// comes from routines and plugins, and PowerShell reads more than ' as a
// quote (‘ ’ ‚ ‛ too), so text written in could end the string and run.
const ToastScript = toastLoad + `
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($env:` + toastAppEnv + `).Show((New-Object Windows.UI.Notifications.ToastNotification $x))`

// toastLoad loads the toast's XML into $x.
const toastLoad = `$ErrorActionPreference = 'Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$x = New-Object Windows.Data.Xml.Dom.XmlDocument
$x.LoadXml($env:` + toastXMLEnv + `)`

const (
	toastXMLEnv = "AUTONOMATOR_TOAST_XML"
	toastAppEnv = "AUTONOMATOR_TOAST_APP"
)

// ToastEnv is what ToastScript reads: the toast's XML, and the app's
// AppUserModelID it's shown as.
func ToastEnv(aumid, xml string) []string {
	return []string{toastXMLEnv + "=" + xml, toastAppEnv + "=" + aumid}
}

// ICO wraps a PNG in an .ico file (one image, PNG-compressed, as Windows
// Vista and later read), which is what the tray icon and its menu's icons
// are on Windows. The PNG's size is read from its header.
func ICO(png []byte) ([]byte, error) {
	if len(png) < 24 || string(png[1:4]) != "PNG" {
		return nil, fmt.Errorf("not a PNG")
	}
	w, h := binary.BigEndian.Uint32(png[16:20]), binary.BigEndian.Uint32(png[20:24])
	size := func(v uint32) byte {
		if v >= 256 {
			return 0 // 0 means 256
		}
		return byte(v)
	}
	out := make([]byte, 22, 22+len(png))
	binary.LittleEndian.PutUint16(out[2:], 1) // icon
	binary.LittleEndian.PutUint16(out[4:], 1) // one image
	out[6], out[7] = size(w), size(h)
	binary.LittleEndian.PutUint16(out[10:], 1)  // planes
	binary.LittleEndian.PutUint16(out[12:], 32) // bits per pixel
	binary.LittleEndian.PutUint32(out[14:], uint32(len(png)))
	binary.LittleEndian.PutUint32(out[18:], 22)
	return append(out, png...), nil
}

// MenuLabel is a menu item's text as Windows shows it: & marks a shortcut
// key, so it's doubled to show as itself.
func MenuLabel(text string) string { return strings.ReplaceAll(text, "&", "&&") }
