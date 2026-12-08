// Package pwsh is what the tray needs to hand Windows PowerShell a script:
// the script encoded as -EncodedCommand takes it, which no shell between
// (cmd's parsing, say) reads anything in, and words quoted for it. Plain
// Go, so it's tested on every OS.
package pwsh

import (
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

// Encode is a script as -EncodedCommand takes it: UTF-16LE, base64.
func Encode(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// Quote is s as a single-quoted PowerShell string, read as it is: each
// quote doubled, PowerShell's own (‘ ’ ‚ ‛, which it also ends a
// single-quoted string at) as well as '.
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

// Call is a script running command (its arguments one by one) with the call
// operator, each word quoted: `& 'C:\app\bin\x.exe' 'a' 'b'`.
func Call(command []string) string {
	words := make([]string, len(command))
	for i, w := range command {
		words[i] = Quote(w)
	}
	return "& " + strings.Join(words, " ")
}
