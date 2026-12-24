package looplayout

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	textSize   = 11.0
	lineHeight = 13.5
	nameSize   = 12.0
	wakeIcon   = 12.0
	boldWidth  = 1.06
)

func textWidth(text string, size float64) float64 {
	ems := 0.0
	for _, r := range text {
		switch {
		case strings.ContainsRune("iljIJ '.,:;!|()-", r):
			ems += 0.28
		case strings.ContainsRune("ftr/_", r):
			ems += 0.39
		case strings.ContainsRune("czsvykxFL", r):
			ems += 0.51
		case strings.ContainsRune("mwMW@…—", r):
			ems += 0.9
		case strings.ContainsRune("DGHNOQU", r):
			ems += 0.75
		default:
			ems += 0.6
		}
	}
	return ems * size
}

func nameWidth(name string) float64 { return textWidth(name, nameSize) * boldWidth }

func shortened(name string) string {
	letters := []rune(name)
	short := name
	for kept := len(letters) - 1; kept > 0 && nameWidth(short) > longestName; kept-- {
		short = string(letters[:kept/2]) + "…" + string(letters[len(letters)-(kept-kept/2):])
	}
	return short
}

func wrapped(text string, width float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		longer := strings.TrimSpace(line + " " + word)
		if line != "" && textWidth(longer, textSize) > width {
			lines, longer = append(lines, line), word
		}
		line = longer
	}
	return append(lines, line)
}

func (t *Element) wrapped() (name, wake []string) {
	name = wrapped(t.Does, columnWidth-10)
	if !t.ByItself && len(t.WokenFrom) == 0 {
		wake = wrapped(t.When, columnWidth-10-wakeIcon)
	}
	return name, wake
}

func (t *Element) lines() int {
	name, wake := t.wrapped()
	return len(name) + len(wake)
}

func (t *Element) words(x, firstY float64) (name, wake *runstatus.Words) {
	does, by := t.wrapped()
	says := said(does, x, firstY)
	if len(by) > 0 {
		y := firstY + float64(len(does))*lineHeight
		wakes := said(by, x+wakeIcon/2, y)
		wakes.Icon = &runstatus.Icon{Name: t.Icon, X: tenth(x - textWidth(by[0], textSize)/2 - 2), Y: tenth(y)}
		wake = &wakes
	}
	return &says, wake
}
