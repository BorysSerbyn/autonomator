package winshell

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestActivationRoundTrip(t *testing.T) {
	for _, action := range []string{"default", "ack", "a b/c&d"} {
		u := ActivationURL("procauto-tray", 42, action)
		id, got, ok := ParseActivation("procauto-tray", u)
		if !ok || id != 42 || got != action {
			t.Errorf("%q: %d %q %v", u, id, got, ok)
		}
	}
	for _, bad := range []string{"other:1/ack", "procauto-tray:x/ack", "procauto-tray:1", "procauto-tray:1/"} {
		if _, _, ok := ParseActivation("procauto-tray", bad); ok {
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
}

// A note's text never becomes part of the script that shows it: PowerShell
// takes ’ (as LLM text often has) for a quote, so it could end a string there.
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

func TestICO(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 16, 32))); err != nil {
		t.Fatal(err)
	}
	ico, err := ICO(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(ico[2:]) != 1 || ico[6] != 16 || ico[7] != 32 ||
		binary.LittleEndian.Uint32(ico[18:]) != 22 || !bytes.Equal(ico[22:], buf.Bytes()) {
		t.Errorf("bad header: % x", ico[:22])
	}
	if _, err := ICO([]byte("nope")); err == nil {
		t.Error("not a PNG, accepted")
	}
}

func TestMenuLabel(t *testing.T) {
	if got := MenuLabel("Q&A"); got != "Q&&A" {
		t.Error(got)
	}
}
