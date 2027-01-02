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

	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

var (
	drawnForARoom = []string{mainLoopDetail, "automations", "evaluators"}
	graphDetails  = append([]string{"graph", "loops"}, drawnForARoom...)
)

type viewLink struct {
	Icon, Title, Href string
	Here              bool
}

type graphPage struct {
	Detail        string
	Nothing       string
	Width, Height float64
	Nodes         []graphNode
	Edges         []graphEdge
	Loops         *loopsDrawn
	Followed      *followedDrawn
	MainLoop      *mainLoopDrawn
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

func (s *Server) graph(detail string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.Cores.Core(r.PathValue("name"))
		if !ok {
			notFound(w, "core")
			return
		}
		asked := r.URL.Query()
		p := page{Title: c.Name + " graph", Back: &link{"/cores/" + c.Name, c.Name}, Core: view(c), Scripts: []string{"pointedcard.js", "followed.js", "mainloop.js", "graph.js"}}
		args := map[string]any{"detail": detail}
		if slices.Contains(drawnForARoom, detail) {
			args = followedArgs(detail, asked, lastRoom(r))
		} else {
			for _, flag := range []string{"hide", "show"} {
				if words := asked[flag]; len(words) > 0 {
					args[flag] = words
				}
			}
		}
		var st wire.RunStatus
		code, err := s.ask(r, "status", args, &st)
		if words := len(asked["hide"]) + len(asked["show"]); code == http.StatusBadGateway && words > 0 {
			if taken, ok := s.takenWords(r, detail, asked); ok && len(taken["hide"])+len(taken["show"]) < words {
				http.Redirect(w, r, graphHref(c.Name, detail, taken), http.StatusSeeOther)
				return
			}
		}
		switch {
		case err != nil && c.Hello != nil && (strings.Contains(err.Error(), fmt.Sprintf("--detail %q", detail)) || strings.Contains(err.Error(), "unknown argument")):
			p.Older = c.Hello.App + " " + c.Hello.Version
		case err != nil:
			p.Error = err.Error()
		case st.Graph == nil:
			for _, why := range reaching(&st) {
				p.Reasons = append(p.Reasons, reason(c.Name, why))
			}
		default:
			p.Graph, p.Views = drawn(c, detail, st, asked), views(c.Name, detail, st.Graph.Views, asked)
			if len(p.Views) > 0 && !slices.ContainsFunc(p.Views, func(v viewLink) bool { return v.Here }) {
				http.Redirect(w, r, p.Views[0].Href, http.StatusSeeOther)
				return
			}
		}
		render(w, http.StatusOK, "graph", p)
	}
}

func chosen(asked url.Values) url.Values {
	words := url.Values{}
	for _, flag := range []string{"hide", "show", "of", "open"} {
		if len(asked[flag]) > 0 {
			words[flag] = slices.Clone(asked[flag])
		}
	}
	return words
}

func views(core, here string, offered []wire.RunStatusGraphView, asked url.Values) []viewLink {
	var links []viewLink
	for _, v := range offered {
		words := asked
		if v.Detail != here {
			words = keptFor(v.Detail, asked)
			for _, other := range graphDetails {
				kept := keptFor(other, asked)
				if other == here {
					kept = chosen(asked)
				}
				if other != v.Detail && len(kept) > 0 {
					words.Set(other, kept.Encode())
				}
			}
		}
		links = append(links, viewLink{Icon: iconOf(v.Icon), Title: v.Title, Href: graphHref(core, v.Detail, words), Here: v.Detail == here})
	}
	return links
}

func keptFor(view string, asked url.Values) url.Values {
	kept, _ := url.ParseQuery(asked.Get(view))
	return chosen(kept)
}

func (s *Server) takenWords(r *http.Request, detail string, asked url.Values) (url.Values, bool) {
	var st wire.RunStatus
	if _, err := s.ask(r, "status", map[string]any{"detail": detail}, &st); err != nil || st.Graph == nil {
		return nil, false
	}
	taken := maps.Clone(asked)
	for _, flag := range []string{"hide", "show"} {
		taken[flag] = slices.DeleteFunc(slices.Clone(asked[flag]), func(word string) bool {
			return !slices.ContainsFunc(st.Graph.Legend, func(k wire.RunStatusLegendGroup) bool { return k.Word == word })
		})
	}
	return taken, true
}

func drawn(c keeper.Core, detail string, st wire.RunStatus, asked url.Values) *graphPage {
	g, core := st.Graph, c.Name
	p := &graphPage{Detail: detail, Nothing: g.Nothing, Width: g.Width, Height: g.Height}
	switch {
	case g.Followed != nil:
		p.Followed = followedIn(core, g.Followed)
		return p
	case g.MainLoop != nil:
		p.MainLoop = &mainLoopDrawn{g.MainLoop, lightOf(c)}
		return p
	case g.Loops != nil:
		p.Loops = loopsIn(core, st)
	default:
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
			chip.Href = graphHref(core, detail, toggled(asked, k.Word, k.Shown))
		}
		p.Legend = append(p.Legend, chip)
	}
	return p
}

func drawnNode(core string, n wire.RunStatusNode, size float64) graphNode {
	node := drawnMark(core, *n.Drawn, size)
	node.Key, node.Health = n.Key, cmp.Or(n.Status.Health, "none")
	if n.Drawn.Name == nil {
		node.Name = shortened(cmp.Or(n.Name, n.Drawn.Title))
	}
	return node
}

func drawnMark(core string, d wire.RunStatusDrawn, size float64) graphNode {
	mark := graphNode{Key: d.Key, Icon: iconOf(d.Icon), Label: d.Label, Summary: oneLine(d.Summary), X: d.X, Y: d.Y, Size: size}
	if d.Opens != nil {
		mark.Href = targetHref(core, *d.Opens)
	}
	return mark
}

func graphHref(core, detail string, q url.Values) string {
	href := "/cores/" + core + "/" + detail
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
		b.WriteString(at(p))
	}
	return b.String()
}

func at(p wire.RunStatusPoint) string { return tenths(p.X) + " " + tenths(p.Y) }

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
