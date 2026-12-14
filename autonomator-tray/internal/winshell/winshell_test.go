package winshell

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestActivationRoundTrip(t *testing.T) {
	for _, action := range []string{"default", "ack", "a b/c&d"} {
		u := ActivationURL("autono-tray", 42, action)
		id, got, ok := ParseActivation("autono-tray", u)
		if !ok || id != 42 || got != action {
			t.Errorf("%q: %d %q %v", u, id, got, ok)
		}
	}
	for _, bad := range []string{"other:1/ack", "autono-tray:x/ack", "autono-tray:1", "autono-tray:1/"} {
		if _, _, ok := ParseActivation("autono-tray", bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestToastXML(t *testing.T) {
	x := Toast{Title: "Run <failed> & more", Body: "it said \"no\"", Actions: []string{"default", "Open", "ack", "Acknowledge"}, Persistent: true}.XML("pa", 7)
	if err := xml.Unmarshal([]byte(x), new(struct{})); err != nil {
		t.Fatalf("not XML: %v\n%s", err, x)
	}
	for _, want := range []string{`launch="pa:7/default"`, `activationType="protocol"`, `scenario="reminder"`,
		`content="Acknowledge"`, `arguments="pa:7/ack"`, "Run &lt;failed&gt; &amp; more"} {
		if !strings.Contains(x, want) {
			t.Errorf("lacks %s:\n%s", want, x)
		}
	}
	plain := Toast{Title: "Hi"}.XML("pa", 1)
	if strings.Contains(plain, "<actions>") || strings.Contains(plain, "launch=") || strings.Contains(plain, "scenario") {
		t.Errorf("a plain toast has actions: %s", plain)
	}
	if long := (Toast{Title: "Hi", Persistent: true}).XML("pa", 1); !strings.Contains(long, `duration="long"`) {
		t.Errorf("a persistent toast without buttons isn't long: %s", long)
	}
	if urgent := (Toast{Title: "Hi", Urgent: true}).XML("pa", 1); !strings.Contains(urgent, `scenario="urgent"`) {
		t.Errorf("an urgent toast isn't: %s", urgent)
	}
	if waits := (Toast{Title: "Hi", Urgent: true, Persistent: true, Actions: []string{"default", "Open", "ack", "Acknowledge"}}).XML("pa", 1); !strings.Contains(waits, `scenario="reminder"`) {
		t.Errorf("an urgent one that waits doesn't stay: %s", waits)
	}
}

func TestToastContentIsntScript(t *testing.T) {
	hostile := "It’s done’); Start-Process calc; (‘"
	xml := Toast{Title: hostile, Body: "it's"}.XML("pa", 1)
	env := ToastEnv("com.example.app", xml)
	if strings.Contains(ToastScript, "’") || strings.Contains(ToastScript, "calc") {
		t.Fatalf("the script holds the note's text:\n%s", ToastScript)
	}
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	if got[toastXMLEnv] != xml || got[toastAppEnv] != "com.example.app" {
		t.Errorf("env %v", env)
	}
	for _, name := range []string{toastXMLEnv, toastAppEnv} {
		if !strings.Contains(ToastScript, "$env:"+name) {
			t.Errorf("the script doesn't read %s", name)
		}
	}
}

func TestMenuLabel(t *testing.T) {
	if got := MenuLabel("Q&A"); got != "Q&&A" {
		t.Error(got)
	}
}
