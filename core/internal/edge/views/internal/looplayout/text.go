package looplayout

import (
	"math"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	textSize     = 11.0
	lineHeight   = 13.5
	nameSize     = 12.0
	boldWidth    = 1.06
	wakeIconSize = 10.0
	wakeIconRoom = 12.0
	wordsRoom    = columnWidth - 10
	narrowerStep = 4.0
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

func shortened(text string, size, room float64) string {
	letters, short := []rune(text), text
	for kept := len(letters) - 1; kept > 0 && textWidth(short, size) > room; kept-- {
		short = string(letters[:kept/2]) + "…" + string(letters[len(letters)-(kept-kept/2):])
	}
	return short
}

func wrapped(text string, size, room float64) []string {
	words := strings.Fields(text)
	widths := make([]float64, len(words))
	for i, word := range words {
		words[i] = shortened(word, size, room)
		widths[i] = textWidth(words[i], size)
	}
	space := textWidth(" ", size)
	linesIn := func(room float64) (starts []int) {
		across := math.Inf(1)
		for i, width := range widths {
			if across += space + width; across > room {
				starts, across = append(starts, i), width
			}
		}
		return starts
	}
	starts := linesIn(room)
	for narrower := room - narrowerStep; narrower > 0; narrower -= narrowerStep {
		closer := linesIn(narrower)
		if len(closer) > len(starts) {
			break
		}
		starts = closer
	}
	lines := make([]string, len(starts))
	for i, start := range starts {
		end := len(words)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		lines[i] = strings.Join(words[start:end], " ")
	}
	return lines
}

func (l *Loop) nameOf(n Thing) string { return shortened(n.Name, nameSize, longestName/boldWidth) }

func (t *Element) wrapped() (name, wake []string) {
	name = wrapped(t.Does, textSize, wordsRoom)
	if !t.ByItself && len(t.WokenFrom) == 0 {
		wake = wrapped(t.When, textSize, wordsRoom-wakeIconRoom)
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
		wakes := said(by, x+wakeIconRoom/2, y)
		wakes.Icon = &runstatus.Icon{Name: t.Icon, X: tenths.Of(x - textWidth(by[0], textSize)/2 - 2), Y: tenths.Of(y), Size: wakeIconSize}
		wake = &wakes
	}
	return &says, wake
}

func said(lines []string, x, y float64) runstatus.Words {
	return runstatus.Words{Lines: lines, X: tenths.Of(x), Y: tenths.Of(y)}
}
