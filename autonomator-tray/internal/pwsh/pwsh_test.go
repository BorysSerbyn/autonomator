package pwsh

import (
	"encoding/base64"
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
