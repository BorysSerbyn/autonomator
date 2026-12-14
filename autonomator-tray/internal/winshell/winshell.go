package winshell

import (
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type Toast struct {
	Title, Body string
	Actions     []string
	Persistent  bool
	Urgent      bool
}

func ActivationURL(scheme string, id uint32, action string) string {
	return scheme + ":" + strconv.FormatUint(uint64(id), 10) + "/" + url.PathEscape(action)
}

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
	switch {
	case t.Persistent && buttons > 0:
		attr("scenario", "reminder")
	case t.Urgent:
		attr("scenario", "urgent")
		if t.Persistent {
			attr("duration", "long")
		}
	case t.Persistent:
		attr("duration", "long")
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

const KeptToasts = 20

const ToastScript = toastLoad + `
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($env:` + toastAppEnv + `).Show((New-Object Windows.UI.Notifications.ToastNotification $x))`

const toastLoad = `$ErrorActionPreference = 'Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$x = New-Object Windows.Data.Xml.Dom.XmlDocument
$x.LoadXml($env:` + toastXMLEnv + `)`

const (
	toastXMLEnv = "AUTONOMATOR_TOAST_XML"
	toastAppEnv = "AUTONOMATOR_TOAST_APP"
)

func ToastEnv(aumid, xml string) []string {
	return []string{toastXMLEnv + "=" + xml, toastAppEnv + "=" + aumid}
}

func ICO(png []byte) ([]byte, error) {
	if len(png) < 24 || string(png[1:4]) != "PNG" {
		return nil, fmt.Errorf("not a PNG")
	}
	w, h := binary.BigEndian.Uint32(png[16:20]), binary.BigEndian.Uint32(png[20:24])
	size := func(v uint32) byte {
		if v >= 256 {
			return 0
		}
		return byte(v)
	}
	out := make([]byte, 22, 22+len(png))
	binary.LittleEndian.PutUint16(out[2:], 1)
	binary.LittleEndian.PutUint16(out[4:], 1)
	out[6], out[7] = size(w), size(h)
	binary.LittleEndian.PutUint16(out[10:], 1)
	binary.LittleEndian.PutUint16(out[12:], 32)
	binary.LittleEndian.PutUint32(out[14:], uint32(len(png)))
	binary.LittleEndian.PutUint32(out[18:], 22)
	return append(out, png...), nil
}

func MenuLabel(text string) string { return strings.ReplaceAll(text, "&", "&&") }
