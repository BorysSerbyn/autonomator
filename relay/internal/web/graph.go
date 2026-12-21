package web

import (
	"cmp"
	"io/fs"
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

type graphView struct {
	Width, Height, Radius float64
	Nodes                 []graphNode
	Edges                 []graphEdge
	Legend                []legendChip
}

func (g graphView) GlyphAt() float64 { return -g.Radius / 2 }

func (g graphView) DotAt() float64 { return g.Radius * 0.7 }

func (g graphView) NameAt() float64 { return g.Radius + 3 }

type graphNode struct {
	Key, Icon, Name, Label, Summary, Health, Href string
	X, Y                                          float64
}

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

func (s *Server) graph(w http.ResponseWriter, r *http.Request) {
	c, ok := s.Cores.Core(r.PathValue("name"))
	if !ok {
		notFound(w, "core")
		return
	}
	asked := r.URL.Query()
	p := page{Title: c.Name + " graph", Back: &link{"/cores/" + c.Name, c.Name}, Core: view(c), Script: "graph.js"}
	args := map[string]any{"detail": "graph"}
	for _, flag := range []string{"hide", "show"} {
		if words := asked[flag]; len(words) > 0 {
			args[flag] = words
		}
	}
	var st wire.RunStatus
	code, err := s.ask(r, "status", args, &st)
	if words := len(asked["hide"]) + len(asked["show"]); code == http.StatusBadGateway && words > 0 {
		if taken, ok := s.takenWords(r, asked); ok && len(taken["hide"])+len(taken["show"]) < words {
			http.Redirect(w, r, graphHref(c.Name, taken), http.StatusSeeOther)
			return
		}
	}
	switch {
	case err != nil:
		p.Error = err.Error()
	case st.Graph == nil:
		for _, why := range reaching(&st) {
			p.Reasons = append(p.Reasons, reason(c.Name, why))
		}
	default:
		p.Graph = drawn(c.Name, st, asked)
	}
	render(w, http.StatusOK, "graph", p)
}

func (s *Server) takenWords(r *http.Request, asked url.Values) (url.Values, bool) {
	var st wire.RunStatus
	if _, err := s.ask(r, "status", map[string]any{"detail": "graph"}, &st); err != nil || st.Graph == nil {
		return nil, false
	}
	taken := url.Values{}
	for _, flag := range []string{"hide", "show"} {
		for _, word := range asked[flag] {
			if slices.ContainsFunc(st.Graph.Legend, func(k wire.RunStatusLegendGroup) bool { return k.Word == word }) {
				taken[flag] = append(taken[flag], word)
			}
		}
	}
	return taken, true
}

func drawn(core string, st wire.RunStatus, asked url.Values) *graphView {
	g := st.Graph
	v := &graphView{Width: g.Width, Height: g.Height, Radius: g.IconSize / 2}
	for _, n := range st.Nodes {
		d := n.Drawn
		if d == nil {
			continue
		}
		node := graphNode{Key: n.Key, Icon: iconOf(d.Icon), Name: shortened(cmp.Or(n.Name, d.Title)), Label: d.Label,
			Summary: oneLine(d.Summary), Health: cmp.Or(n.Status.Health, "none"), X: d.X, Y: d.Y}
		if d.Opens != nil {
			node.Href = targetHref(core, *d.Opens)
		}
		v.Nodes = append(v.Nodes, node)
		for _, e := range d.Edges {
			v.Edges = append(v.Edges, graphEdge{From: n.Key, To: e.To, Path: route(e.Points)})
		}
	}
	for _, k := range g.Legend {
		chip := legendChip{Icon: iconOf(k.Icon), Title: k.Title, Word: k.Word, Shown: k.Shown}
		if k.Word != "" {
			chip.Href = graphHref(core, toggled(asked, k.Word, k.Shown))
		}
		v.Legend = append(v.Legend, chip)
	}
	return v
}

func graphHref(core string, q url.Values) string {
	href := "/cores/" + core + "/graph"
	if enc := q.Encode(); enc != "" {
		href += "?" + enc
	}
	return href
}

func toggled(asked url.Values, word string, shown bool) url.Values {
	q := url.Values{"hide": slices.Clone(asked["hide"]), "show": slices.Clone(asked["show"])}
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
