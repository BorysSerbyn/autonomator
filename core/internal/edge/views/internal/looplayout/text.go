package looplayout

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	textSize        = 11.0
	lineHeight      = 13.5
	nameSize        = 12.0
	triggerIconSize = 10.0
	triggerIconRoom = 12.0
	wordsRoom       = columnWidth - 10
)

func (l *Loop) nameOf(n Thing) string {
	return lettering.Shortened(n.Name, nameSize, longestName/lettering.Bold)
}

func (t *Element) wrapped() (name, trigger []string) {
	return lettering.Wrapped(t.Does, textSize, wordsRoom), lettering.Wrapped(t.When, textSize, wordsRoom-triggerIconRoom)
}

func (t *Element) lines() int {
	name, trigger := t.wrapped()
	return len(name) + len(trigger)
}

func (t *Element) words(x, firstY float64) (name, trigger *runstatus.Words) {
	does, by := t.wrapped()
	says := said(does, x, firstY)
	if len(by) > 0 {
		y := firstY + float64(len(does))*lineHeight
		when := said(by, x+triggerIconRoom/2, y)
		when.Icon = &runstatus.Icon{Name: t.Icon, X: tenths.Of(x - lettering.Width(by[0], textSize)/2 - 2), Y: tenths.Of(y), Size: triggerIconSize}
		trigger = &when
	}
	return &says, trigger
}

func said(lines []string, x, y float64) runstatus.Words {
	return runstatus.Words{Lines: lines, X: tenths.Of(x), Y: tenths.Of(y)}
}
