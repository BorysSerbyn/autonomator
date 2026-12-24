package web

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

type graphView struct{ word, icon, title, drawing string }

var graphViews = []graphView{{"graph", "graph", "Relies on", "graph"}, {"loops", "loop", "Control loops", "control loops"}}

type viewLink struct {
	Icon, Title, Href string
	Here              bool
}

type graphPage struct {
	View, Title   string
	Width, Height float64
	Nodes         []graphNode
	Edges         []graphEdge
	Loops         *loopsDrawn
	Legend        []legendChip
}

type graphNode struct {
	Key, Icon, Name, Label, Summary, Health, Href string
	X, Y, Size                                    float64
	Bare                                          bool
}

func (n graphNode) Radius() float64 { return n.Size / 2 }

func (n graphNode) Glyph() float64 {
	if n.Bare {
		return n.Size
	}
	return n.Size * 0.55
}

func (n graphNode) GlyphAt() float64 { return -n.Glyph() / 2 }

func (n graphNode) DotAt() float64 { return n.Size * 0.35 }

func (n graphNode) NameAt() float64 { return n.Radius() + 3 }

type graphEdge struct{ From, To, Path string }

type legendChip struct {
	Icon, Title, Word, Href string
	Shown                   bool
}

const graphIcons = "icons/graph.svg"

var drawnIcons = func() []string {
	b, _ := fs.ReadFile(pwa.Static, graphIcons)
	var ids []string
	for _, m := range regexp.MustCompile(`<symbol id="([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
		ids = append(ids, m[1])
	}
	return ids
}()

func iconOf(name string) string {
	if slices.Contains(drawnIcons, name) {
		return name
	}
	return "circle"
}

func (s *Server) graph(v graphView) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.Cores.Core(r.PathValue("name"))
		if !ok {
			notFound(w, "core")
			return
		}
		asked := r.URL.Query()
		p := page{Title: c.Name + " " + v.drawing, Back: &link{"/cores/" + c.Name, c.Name}, Core: view(c), Script: "graph.js", Drawing: v.drawing, Views: views(c.Name, v, asked)}
		args := map[string]any{"detail": v.word}
		for flag, words := range chosen(asked) {
			args[flag] = words
		}
		var st wire.RunStatus
		code, err := s.ask(r, "status", args, &st)
		if words := len(asked["hide"]) + len(asked["show"]); code == http.StatusBadGateway && words > 0 {
			if taken, ok := s.takenWords(r, v, asked); ok && len(taken["hide"])+len(taken["show"]) < words {
				http.Redirect(w, r, graphHref(c.Name, v, taken), http.StatusSeeOther)
				return
			}
		}
		switch {
		case err != nil && strings.Contains(err.Error(), fmt.Sprintf("--detail %q", v.word)) && c.Hello != nil:
			p.Older = c.Hello.App + " " + c.Hello.Version
		case err != nil:
			p.Error = err.Error()
		case st.Graph == nil:
			for _, why := range reaching(&st) {
				p.Reasons = append(p.Reasons, reason(c.Name, why))
			}
		default:
			p.Graph = drawn(c.Name, v, st, asked)
		}
		render(w, http.StatusOK, "graph", p)
	}
}

const otherView = "other"

func chosen(asked url.Values) url.Values {
	words := url.Values{}
	for _, flag := range []string{"hide", "show"} {
		if len(asked[flag]) > 0 {
			words[flag] = slices.Clone(asked[flag])
		}
	}
	return words
}

func views(core string, here graphView, asked url.Values) []viewLink {
	var links []viewLink
	for _, v := range graphViews {
		words := asked
		if v != here {
			others, _ := url.ParseQuery(asked.Get(otherView))
			words = chosen(others)
			if mine := chosen(asked).Encode(); mine != "" {
				words.Set(otherView, mine)
			}
		}
		links = append(links, viewLink{Icon: v.icon, Title: v.title, Href: graphHref(core, v, words), Here: v == here})
	}
	return links
}

func (s *Server) takenWords(r *http.Request, v graphView, asked url.Values) (url.Values, bool) {
	var st wire.RunStatus
	if _, err := s.ask(r, "status", map[string]any{"detail": v.word}, &st); err != nil || st.Graph == nil {
		return nil, false
	}
	taken := maps.Clone(asked)
	for flag, words := range chosen(asked) {
		taken[flag] = slices.DeleteFunc(words, func(word string) bool {
			return !slices.ContainsFunc(st.Graph.Legend, func(k wire.RunStatusLegendGroup) bool { return k.Word == word })
		})
	}
	return taken, true
}

func drawn(core string, v graphView, st wire.RunStatus, asked url.Values) *graphPage {
	g := st.Graph
	p := &graphPage{View: v.word, Title: v.title, Width: g.Width, Height: g.Height}
	if g.Loops != nil {
		p.Loops = loopsIn(core, st)
	} else {
		for _, n := range st.Nodes {
			if n.Drawn == nil {
				continue
			}
			p.Nodes = append(p.Nodes, drawnNode(core, n, g.IconSize))
			for _, e := range n.Drawn.Edges {
				p.Edges = append(p.Edges, graphEdge{From: n.Key, To: e.To, Path: route(e.Points)})
			}
		}
	}
	for _, k := range g.Legend {
		chip := legendChip{Icon: iconOf(k.Icon), Title: k.Title, Word: k.Word, Shown: k.Shown}
		if k.Word != "" {
			chip.Href = graphHref(core, v, toggled(asked, k.Word, k.Shown))
		}
		p.Legend = append(p.Legend, chip)
	}
	return p
}

func drawnNode(core string, n wire.RunStatusNode, size float64) graphNode {
	d := n.Drawn
	node := graphNode{Key: n.Key, Icon: iconOf(d.Icon), Label: d.Label, Summary: oneLine(d.Summary), Health: cmp.Or(n.Status.Health, "none"), X: d.X, Y: d.Y, Size: size}
	if d.Name == nil {
		node.Name = shortened(cmp.Or(n.Name, d.Title))
	}
	if d.Opens != nil {
		node.Href = targetHref(core, *d.Opens)
	}
	return node
}

func graphHref(core string, v graphView, q url.Values) string {
	href := "/cores/" + core + "/" + v.word
	if enc := q.Encode(); enc != "" {
		href += "?" + enc
	}
	return href
}

func toggled(asked url.Values, word string, shown bool) url.Values {
	q := maps.Clone(asked)
	maps.Copy(q, chosen(asked))
	undone, added := "hide", "show"
	if shown {
		undone, added = "show", "hide"
	}
	if i := slices.Index(q[undone], word); i >= 0 {
		q[undone] = slices.Delete(q[undone], i, i+1)
	} else {
		q[added] = append(q[added], word)
	}
	return q
}

func route(points []wire.RunStatusPoint) string {
	var b strings.Builder
	for i, p := range points {
		if i == 0 {
			b.WriteString("M")
		} else {
			b.WriteString("L")
		}
		b.WriteString(tenths(p.X) + " " + tenths(p.Y))
	}
	return b.String()
}

func tenths(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

const shownName = 14

func shortened(name string) string {
	runes := []rune(name)
	if len(runes) <= shownName {
		return name
	}
	head := (shownName - 1) / 2
	return string(runes[:head]) + "…" + string(runes[len(runes)-(shownName-1-head):])
}
