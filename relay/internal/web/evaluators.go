package web

import (
	"cmp"
	"maps"
	"net/url"

	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type evaluatorsDrawn struct {
	Drawing evaluatorsDrawing
	Rows    []rowLink
	Latest  []wire.RunStatusChange
	Tall    bool
}

type evaluatorsDrawing struct {
	*wire.RunStatusEvaluators
	Nodes []evaluatorsNode `json:"nodes"`
}

type evaluatorsNode struct {
	Key     string   `json:"key"`
	Icon    string   `json:"icon"`
	Group   string   `json:"group"`
	Label   string   `json:"label"`
	Summary string   `json:"summary"`
	Says    []string `json:"says,omitempty"`
	Health  string   `json:"health"`
	Idling  bool     `json:"idling"`
	Href    string   `json:"-"`
	X       float64  `json:"x"`
	Y       float64  `json:"y"`
	Size    float64  `json:"size"`
	Joined  []int    `json:"joined,omitempty"`
}

type rowLink struct {
	Key, Name, Href string
	Open            bool
}

func evaluatorsIn(core string, st wire.RunStatus, asked url.Values) *evaluatorsDrawn {
	e := st.Graph.Evaluators
	d := &evaluatorsDrawn{Drawing: evaluatorsDrawing{RunStatusEvaluators: e}, Tall: asked.Has("tall")}
	for _, n := range st.Nodes {
		if n.Drawn == nil {
			continue
		}
		mark := drawnMark(core, *n.Drawn, n.Drawn.Size)
		d.Drawing.Nodes = append(d.Drawing.Nodes, evaluatorsNode{Key: n.Key, Icon: mark.Icon, Group: n.Drawn.Group, Label: mark.Label, Summary: mark.Summary, Says: n.Drawn.Says,
			Health: cmp.Or(n.Status.Health, "none"), Idling: n.Status.Idling, Href: mark.Href, X: mark.X, Y: mark.Y, Size: mark.Size, Joined: n.Drawn.Joined})
	}
	for _, r := range e.Rows {
		if r.Press != nil && len(r.Title.Words) > 0 {
			d.Rows = append(d.Rows, rowLink{Key: r.Key, Name: r.Title.Words[0].Text, Href: graphHref(core, "evaluators", pressed(asked, *r.Press)), Open: r.Title.Arrow != nil && r.Title.Arrow.Open})
		}
	}
	for _, c := range e.Changes {
		if !c.Quiet {
			d.Latest = append(d.Latest, c)
		}
	}
	return d
}

func pressed(asked url.Values, press wire.RunStatusPress) url.Values {
	if press.Flag != "open" {
		return toggled(asked, press.Word, press.Flag == "hide")
	}
	q := maps.Clone(asked)
	q.Del("open")
	if press.Word != "" {
		q.Set("open", press.Word)
	}
	return q
}
