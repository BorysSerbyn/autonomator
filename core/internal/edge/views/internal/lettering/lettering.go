package lettering

import (
	"math"
	"strings"
)

const (
	Bold         = 1.06
	narrowerStep = 4.0
)

func Width(text string, size float64) float64 {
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

func Shortened(text string, size, room float64) string {
	letters, short := []rune(text), text
	for kept := len(letters) - 1; kept > 0 && Width(short, size) > room; kept-- {
		short = string(letters[:kept/2]) + "…" + string(letters[len(letters)-(kept-kept/2):])
	}
	return short
}

func Cut(text string, size, room float64) string {
	letters, short := []rune(text), text
	for kept := len(letters) - 1; kept > 0 && Width(short, size) > room; kept-- {
		short = strings.TrimSpace(string(letters[:kept])) + "…"
	}
	return short
}

func Wrapped(text string, size, room float64) []string {
	words := strings.Fields(text)
	widths := make([]float64, len(words))
	for i, word := range words {
		words[i] = Shortened(word, size, room)
		widths[i] = Width(words[i], size)
	}
	space := Width(" ", size)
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
