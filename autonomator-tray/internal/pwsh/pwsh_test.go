package pwsh

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestEncode(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString(Encode("Hi ’é"))
	if err != nil || len(b)%2 != 0 {
		t.Fatalf("%v, %d bytes", err, len(b))
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	if got := string(utf16.Decode(u)); got != "Hi ’é" {
		t.Errorf("%q", got)
	}
}

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Users\Tom & Jerry (x)\a.exe`: `'C:\Users\Tom & Jerry (x)\a.exe'`,
		"O'Brien":                        `'O''Brien'`,
		"it’s ‘x’ ‚y‛":                   `'it’’s ‘‘x’’ ‚‚y‛‛'`,
		"":                               `''`,
	} {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCall(t *testing.T) {
	got := Call([]string{`C:\a b\x.exe`, "routines", "show", "it’s"})
	if want := `& 'C:\a b\x.exe' 'routines' 'show' 'it’’s'`; got != want {
		t.Errorf("%q", got)
	}
	if strings.Count(got, "&") != 1 {
		t.Error(got)
	}
}
