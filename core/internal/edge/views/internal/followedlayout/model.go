package followedlayout

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Group string

const (
	Automations Group = "automation"
	Remotes     Group = "remote"
	Shared      Group = "shared"
	Internal    Group = "internal"
)

type Evaluator struct {
	Name, Part string
	Of         *Thing
	Step       int
	State      []string
	Hears      []*Evaluator
	HeardBy    []*Evaluator
	Health     runstatus.Health
}

type Thing struct {
	Key, Name, Kind, Called, Icon string
	Group                         Group
	Evaluators                    []*Evaluator
	Opens                         *runstatus.Target
}

func (t *Thing) its(part string) *Evaluator {
	if t != nil {
		for _, e := range t.Evaluators {
			if e.Part == part {
				return e
			}
		}
	}
	return nil
}

func (t *Thing) health() runstatus.Health {
	if e := t.its(engine.TheStatus); e != nil {
		return e.Health
	}
	return ""
}

type End struct {
	Word    string
	Shows   *Evaluator
	Reached *Evaluator
	Led     map[string]bool
}

type Change struct {
	Key, At, Name, What, Took string
	Of                        []string
	Ran                       map[string]Ran
	Through                   map[string]bool
	Because                   string
	Quiet                     bool
}

type Ran struct {
	New    bool
	Health runstatus.Health
}

func (c *Change) worksOut(e *Evaluator) bool { return c != nil && e != nil && c.Ran[e.Name].New }

type Row struct {
	Name, Says string
	Health     runstatus.Health
	By         *Evaluator
	Remote     string
}

type Notice struct {
	Title, Body, At string
	Waits, New      bool
}

type Remote struct {
	Name, Says string
	Health     runstatus.Health
}

type ToSetUp struct{ Title, Fix string }

type Update struct {
	Title, Short, Says, Looked string
	New                        bool
}

type Usage struct {
	Short  string
	Says   string
	Limits []Limit
}

type Limit struct {
	Used, Of, Says string
	Share          float64
}

type Seen struct {
	Automations, Streams []Row
	Notices              []Notice
	Remotes              []Remote
	Setup                []ToSetUp
	Update               Update
	Usage                Usage
}

type Model struct {
	Things    []*Thing
	Each      []*Evaluator
	Ends      []End
	Changes   []*Change
	Tick      string
	App       string
	Status    string
	Waiting   map[string]bool
	Seen      Seen
	Says      func(piece string) string
	Elsewhere map[string]string
}

type drawn struct {
	*Model
	things map[string]*Thing
	each   map[string]*Evaluator
	pieces []string
	core   *Thing
	day    *Evaluator
}

const theApp = "core"

func (m *Model) indexed() *drawn {
	d := &drawn{Model: m, things: map[string]*Thing{}, each: map[string]*Evaluator{}}
	for _, t := range m.Things {
		d.things[t.Key] = t
	}
	d.core = d.things[theApp]
	d.day = d.core.its(engine.WhatDayItIs)
	for _, e := range m.Each {
		d.each[e.Name] = e
		for _, p := range e.State {
			if !slices.Contains(d.pieces, p) {
				d.pieces = append(d.pieces, p)
			}
		}
	}
	return d
}

func (d *drawn) end(word string) *End {
	for i := range d.Ends {
		if d.Ends[i].Word == word {
			return &d.Ends[i]
		}
	}
	return &End{Word: word}
}

func (d *drawn) shows(word string) *Evaluator { return d.end(word).Shows }

func thingOf(piece string) string {
	thing, _ := parted(piece)
	return thing
}

func parted(name string) (thing, part string) {
	at := strings.LastIndex(name, ": ")
	if at < 0 {
		return name, ""
	}
	return name[:at], name[at+2:]
}

var besidesAnAutomation = []string{"history", "to-do"}

func isBesideOne(t *Thing) bool { return slices.Contains(besidesAnAutomation, t.Kind) }

func (d *drawn) beside(t *Thing) (things []*Thing) {
	if isAutomation(t) {
		for _, kind := range besidesAnAutomation {
			if is := d.things[kind+":"+t.Name]; is != nil {
				things = append(things, is)
			}
		}
	}
	return things
}

func rowOf(piece string) string {
	thing := thingOf(piece)
	if kind, name, _ := strings.Cut(thing, ":"); slices.Contains(besidesAnAutomation, kind) {
		return string(Automations) + ":" + name
	}
	return thing
}

var kinds = []string{"automation", "plugin", "tool", "sign-in", "app", "stream", "permission"}

func byKind(a, b *Thing) int {
	return cmp.Or(cmp.Compare(kindRank(a), kindRank(b)), cmp.Compare(a.Name, b.Name))
}

func kindRank(t *Thing) int {
	if at := slices.Index(kinds, t.Kind); at >= 0 {
		return at
	}
	return len(kinds)
}

func counted(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func needMe(n int) string {
	if n == 1 {
		return "1 needs me"
	}
	return fmt.Sprintf("%d need me", n)
}

func isBad(h runstatus.Health) bool {
	return h == runstatus.HealthError || h == runstatus.HealthAttention
}

var healthsByWorst = []runstatus.Health{"", runstatus.HealthNone, runstatus.HealthOK, runstatus.HealthAttention, runstatus.HealthError}

func worst(of []*Thing) (is runstatus.Health) {
	for _, t := range of {
		if h := t.health(); slices.Index(healthsByWorst, h) > slices.Index(healthsByWorst, is) {
			is = h
		}
	}
	return is
}

type graph struct{ word, title, icon string }

var graphs = []graph{
	{"", "Everything", edge.IconGraph},
	{engine.EndStatus, "Status", edge.IconHome},
	{engine.EndSetup, "Setup", edge.IconChecklist},
	{engine.EndAutomations, "Automations", edge.IconClock},
	{engine.EndStreams, "Streams", edge.IconWave},
	{engine.EndNotifications, "Notifications", edge.IconBell},
	{engine.EndRemotes, "Remotes", edge.IconServer},
	{engine.EndUpdates, "Updates", edge.IconGet},
	{engine.EndUsage, "Usage", edge.IconGauge},
}

func graphOf(word string) graph {
	for _, g := range graphs {
		if g.word == word {
			return g
		}
	}
	return graph{}
}
