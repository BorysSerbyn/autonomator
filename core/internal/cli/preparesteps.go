package cli

import (
	"regexp"
	"strings"
)

var stepLinkRE = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)|https?://[^\s)]+`)

func plainSteps(steps string) string {
	return stepLinkRE.ReplaceAllStringFunc(steps, func(m string) string {
		if s := stepLinkRE.FindStringSubmatch(m); s[1] != "" {
			return s[1] + " (" + s[2] + ")"
		}
		return m
	})
}

type stepPart struct{ Text, URL string }

func stepParts(steps string) []stepPart {
	var parts []stepPart
	text := func(s string) {
		if s != "" {
			parts = append(parts, stepPart{Text: s})
		}
	}
	at := 0
	for _, m := range stepLinkRE.FindAllStringSubmatchIndex(steps, -1) {
		text(steps[at:m[0]])
		at = m[1]
		if m[2] >= 0 {
			parts = append(parts, stepPart{Text: steps[m[2]:m[3]], URL: steps[m[4]:m[5]]})
			continue
		}
		addr := strings.TrimRight(steps[m[0]:m[1]], ".,;:!?")
		at = m[0] + len(addr)
		parts = append(parts, stepPart{Text: addr, URL: addr})
	}
	text(steps[at:])
	return parts
}
