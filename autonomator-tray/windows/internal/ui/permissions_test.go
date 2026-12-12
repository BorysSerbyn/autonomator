package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
)

func tellReplies(show string) map[string]string {
	return map[string]string{
		"routines show tell --json":           show,
		"routines trust tell --check --json":  "@trust-tell.json",
		"settings list --routine tell --json": "[]",
		"runs tell --limit 50 --json":         `{"runs":[]}`,
		"memory list --routine tell --json":   "[]",
		"permissions request input-monitoring --json": `{"permission":"input-monitoring","label":"Input Monitoring","state":"missing","asked":true,` +
			`"instructions":"Answer the prompt, or switch on Acme in System Settings > Privacy & Security > Input Monitoring.",` +
			`"where":"in System Settings > Privacy & Security > Input Monitoring","settingsUrl":"x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent"}`,
		"permissions request notifications --json": `{"permission":"notifications","label":"Notifications","state":"not-checked","asked":false,"why":"it can't be asked",` +
			`"where":"in Settings > Notifications","settingsUrl":"x-test:notifications"}`,
	}
}

func TestTheReviewAsksForPermissions(t *testing.T) {
	h, f, _ := newRoutineOnEvents(t, "tell", tellReplies("@routine-tell-off.json"))
	var opened []string
	h.turnOn.granter.openURL = func(u string) error { opened = append(opened, u); return nil }
	test.Tap(button(t, h.Content(), "Trust and Turn On…"))
	c := review(t, h.turnOn)
	mustShow(t, c, "Input Monitoring", "for its stream home-key · Not allowed", "Notifications", "for its plugin notify · Not checked yet",
		"It won't run until Input Monitoring and Notifications are allowed.")
	mustNotShow(t, c, "Full Disk Access")
	mustNotShow(t, c, "Camera")
	if b := button(t, c, "Trust and Turn On"); b.Disabled() {
		t.Error("turning on isn't allowed while a permission is missing")
	}
	if n := len(buttons(c, "Grant…")); n != 2 {
		t.Fatalf("%d Grant… buttons", n)
	}
	test.Tap(buttons(c, "Grant…")[0])
	f.mustHaveRun(t, "permissions request input-monitoring --json")
	if len(opened) != 0 {
		t.Fatalf("opened %q over the OS's prompt", opened)
	}
	mustShow(t, review(t, h.turnOn), "Answer the prompt, or switch on Acme in System Settings > Privacy & Security > Input Monitoring.")
	test.Tap(buttons(review(t, h.turnOn), "Grant…")[1])
	f.mustHaveRun(t, "permissions request notifications --json")
	if strings.Join(opened, ",") != "x-test:notifications" {
		t.Fatalf("opened %q", opened)
	}
	if f.count("routines trust tell --check --json") < 2 {
		t.Error("the review wasn't read again after asking")
	}
}
