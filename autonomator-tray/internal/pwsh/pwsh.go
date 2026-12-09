package pwsh

import (
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

func Encode(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func Quote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, c := range s {
		if strings.ContainsRune(`'‘’‚‛`, c) {
			b.WriteRune(c)
		}
		b.WriteRune(c)
	}
	b.WriteByte('\'')
	return b.String()
}

func Call(command []string) string {
	words := make([]string, len(command))
	for i, w := range command {
		words[i] = Quote(w)
	}
	return "& " + strings.Join(words, " ")
}
