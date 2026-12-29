package followedlayout

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (l *layout) card(word string, x, y, width, height float64, title, says string, opens *runstatus.Target) *mark {
	is := l.put(mark{FollowedMark: runstatus.FollowedMark{Key: endOf(word), Kind: endOfAll, X: x, Y: y, Width: width, Height: height, Radius: rounded(10), Opens: opens,
		Hint: runstatus.Hint{Label: title, Says: []string{says}, Leads: []string{word}}}})
	if opens != nil {
		is.Does = "Click for its page"
	}
	l.ends[word] = is.Key
	l.write(runstatus.FollowedText{Text: title, X: x - width/2 + l.cardPad(), Y: y - height/2 + 17, Size: 13.5, Bold: true, Of: is.Key})
	return is
}

func (l *layout) cardPad() float64 {
	if l.tall {
		return 10
	}
	return 14
}

type contents struct {
	*layout
	of                 *mark
	left, right, y     float64
	inFrom, inTo, wide float64
	boxes              int
}

func (l *layout) contentsOf(card *mark) *contents {
	pad := l.cardPad()
	c := &contents{layout: l, of: card, inFrom: card.X - card.Width/2 + 8, inTo: card.X + card.Width/2 - 8, y: card.Y - card.Height/2}
	c.left, c.right = c.inFrom-8+pad, c.inTo+8-pad
	c.wide = c.right - c.left
	return c
}

func (c *contents) box(from, to, y, height, radius float64, colour string, pale bool) *mark {
	c.boxes++
	return c.put(mark{FollowedMark: runstatus.FollowedMark{Key: fmt.Sprint(c.of.Key, " box ", c.boxes), Of: c.of.Key, Kind: box, X: (from + to) / 2, Y: c.y + y, Width: to - from, Height: height, Radius: rounded(radius), Colour: colour, Pale: pale}, inside: true})
}

func (c *contents) part(y, height float64) *mark {
	is := c.box(c.inFrom, c.inTo, y, height, 8, "page", false)
	c.shade(is)
	return is
}

func (c *contents) shade(over *mark) {
	c.put(mark{FollowedMark: runstatus.FollowedMark{Key: over.Key + " reached", Of: c.of.Key, Kind: reached, X: over.X, Y: over.Y, Width: over.Width, Height: over.Height, Radius: over.Radius}, with: c.of, inside: true})
}

type said struct {
	text        string
	x, y, size  float64
	room        float64
	tone, align string
	bold        bool
}

func (c *contents) say(name string, s said) {
	text := s.text
	if s.room > 0 {
		text = lettering.Cut(text, s.size, s.room)
	}
	c.write(runstatus.FollowedText{Key: c.of.Key + " " + name, Text: text, X: s.x, Y: c.y + s.y, Size: s.size, Tone: s.tone, Align: s.align, Bold: s.bold, Of: c.of.Key})
}

func (c *contents) sign(name, tone string, x, y, size float64) {
	c.icons = append(c.icons, runstatus.FollowedIcon{Name: name, X: x, Y: c.y + y, Size: size, Tone: tone, Of: c.of.Key})
}

func (c *contents) disc(name string, x, y, radius float64, health runstatus.Health) {
	c.layout.disc(mark{FollowedMark: runstatus.FollowedMark{Key: c.of.Key + " " + name, Of: c.of.Key, Kind: status, Health: health}, with: c.of, inside: true}, x, c.y+y, radius)
}

const (
	noticeHeight = 53.0
	mostNotices  = 5
	limitHeight  = 74.0
	remoteHeight = 84.0
)

func (l *layout) endHeight(word string) float64 {
	switch word {
	case engine.EndNotifications:
		return 41 + noticeHeight*mostNotices
	case engine.EndRemotes:
		return 34 + remoteHeight*float64(max(1, min(4, len(l.Seen.Remotes))))
	case engine.EndUpdates:
		return 168
	case engine.EndUsage:
		return max(140, 52+limitHeight*float64(len(l.Seen.Usage.Limits)))
	}
	return 150
}

func (l *layout) whatYouSee(word string, card *mark) {
	c := l.contentsOf(card)
	switch word {
	case engine.EndNotifications:
		c.notices(l.Seen.Notices)
	case engine.EndRemotes:
		c.remotes(l.Seen.Remotes)
	case engine.EndSetup:
		c.setup(l.Seen.Setup)
	case engine.EndUpdates:
		c.update(l.Seen.Update)
	case engine.EndUsage:
		c.usage(l.Seen.Usage)
	}
}

func (c *contents) notices(all []Notice) {
	if len(all) == 0 {
		c.part(35+23, 47)
		c.say("none", said{text: "None yet", x: c.left + 4, y: 58, size: 13, tone: second})
	}
	for i, n := range all[:min(mostNotices, len(all))] {
		y, room := 58+float64(i)*noticeHeight, c.wide-8
		is := c.box(c.inFrom, c.inTo, y, 47, 8, "page", false)
		if n.New {
			c.shade(is)
		}
		c.say(fmt.Sprint("title ", i), said{text: n.Title, x: c.left + 4, y: y - 8, size: 13, room: room - 14 - lettering.Width(n.At, smallTextSize), bold: true})
		c.say(fmt.Sprint("at ", i), said{text: n.At, x: c.right - 4, y: y - 8, size: smallTextSize, tone: third, align: "right"})
		if n.Waits {
			room -= 90
			c.box(c.right-82, c.right-4, y+10, 17, 8.5, "attention", true)
			c.say(fmt.Sprint("waits ", i), said{text: "Acknowledge", x: c.right - 43, y: y + 10, size: smallTextSize, align: "center"})
		}
		c.say(fmt.Sprint("body ", i), said{text: n.Body, x: c.left + 4, y: y + 10, size: 11.5, room: room, tone: second})
	}
}

func (c *contents) remotes(all []Remote) {
	if len(all) == 0 {
		c.part(34+37, 74)
		c.say("none", said{text: "No remotes", x: c.left + 14, y: 71, size: 13, tone: second})
	}
	for i, r := range all[:min(4, len(all))] {
		y := 71 + float64(i)*remoteHeight
		c.part(y, 74)
		c.sign(edge.IconServer, second, c.left+14, y, 20)
		c.say(fmt.Sprint("name ", i), said{text: r.Name, x: c.left + 36, y: y - 9, size: 13.5, room: c.wide - 60, bold: true})
		c.say(fmt.Sprint("says ", i), said{text: r.Says, x: c.left + 36, y: y + 10, size: 11.5, room: c.wide - 60, tone: second})
		c.disc(fmt.Sprint("health ", i), c.right-8, y, 5.5, r.Health)
	}
}

func (c *contents) setup(all []ToSetUp) {
	c.part(36+51, 102)
	title := said{text: "Nothing left to set up", x: c.left + 34, y: 84, size: 13, room: c.wide - 38, bold: true}
	if len(all) == 0 {
		c.sign(edge.IconDone, "ok", c.left+14, 84, 19)
		c.say("title", title)
		return
	}
	c.sign(edge.IconCircle, third, c.left+14, 84, 19)
	first, below := all[0], all[0].Fix
	if len(all) > 1 {
		below = fmt.Sprintf("And %d more", len(all)-1)
	}
	title.text, title.y = first.Title, 75
	c.say("title", title)
	c.say("fix", said{text: below, x: c.left + 34, y: 94, size: 11.5, room: c.wide - 34, tone: second})
}

func (c *contents) update(u Update) {
	health, tone, button, words := "ok", "ok", "faint", second
	if u.New {
		health, tone, button, words = accent, accent, accent, onAccent
	}
	c.box(c.left+1, c.left+35, 72, 34, 17, health, true)
	c.sign(edge.IconLoop, tone, c.left+18, 72, 19)
	c.say("title", said{text: u.Title, x: c.left + 46, y: 63, size: 13.5, room: c.wide - 46, bold: true})
	c.say("says", said{text: u.Says, x: c.left + 46, y: 82, size: 11.5, room: c.wide - 46, tone: second})
	c.say("looked", said{text: u.Looked, x: c.left, y: 136, size: 11.5, room: c.wide - 84, tone: second})
	c.box(c.right-76, c.right, 135, 26, 6, button, false)
	c.say("button", said{text: "Update", x: c.right - 38, y: 135.5, size: 12, tone: words, align: "center"})
}

func (c *contents) usage(u Usage) {
	if len(u.Limits) == 0 {
		for i, text := range lettering.Wrapped(u.Says, 12.5, c.wide) {
			c.say(fmt.Sprint("line ", i), said{text: text, x: c.left, y: 52 + 17*float64(i), size: 12.5, tone: second})
		}
	}
	for i, limit := range u.Limits {
		y := 34 + float64(i)*limitHeight
		c.say(fmt.Sprint("used ", i), said{text: limit.Used, x: c.left, y: y + 22, size: 20, bold: true})
		c.say(fmt.Sprint("of ", i), said{text: limit.Of, x: c.right, y: y + 25, size: 12, tone: second, align: "right"})
		c.box(c.left, c.right, y+43, 10, 5, "faint", false)
		if limit.Share > 0 {
			filled := max(10, c.wide*min(1, limit.Share))
			is := c.box(c.left, c.left+filled, y+43, 10, 5, "none", false)
			c.shade(is)
		}
		c.say(fmt.Sprint("caption ", i), said{text: limit.Says, x: c.left, y: y + 61, size: 11.5, room: c.wide, tone: second})
	}
}

func (l *layout) opensPage(word string) *runstatus.Target {
	pages := map[string]string{engine.EndNotifications: "show-notifications", engine.EndRemotes: "show-remotes", engine.EndSetup: "show-setup", engine.EndUpdates: "show-updates"}
	if pages[word] == "" {
		return nil
	}
	return &runstatus.Target{Action: pages[word]}
}
