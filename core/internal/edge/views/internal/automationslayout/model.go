package automationslayout

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Model struct {
	Automations []*Automation
	Streams     []*Stream
	Jobs        []*Job
	EndedLast   *Ended
}

type Automation struct {
	Name, Icon string
	Runs       string
	Stands     string
	Health     runstatus.Health
	Hooks      []*Hook
}

func (a *Automation) isWell() bool {
	return a.Health == runstatus.HealthOK || a.Health == runstatus.HealthNone
}

func (a *Automation) isOff() bool { return a.Health == runstatus.HealthNone }

func (a *Automation) hears(stream string) bool {
	for _, h := range a.Hooks {
		for _, t := range h.Triggers {
			if t.Stream == stream {
				return true
			}
		}
	}
	return false
}

func (a *Automation) stream() string { return a.Hooks[0].Triggers[0].Stream }

type Hook struct {
	Key, Icon, Does string
	Returns         []string
	Says            []string
	Triggers        []*Trigger
	Folds           bool
}

type Trigger struct {
	Key, Stream, LetsIn string
	Below               []string
	Says                []string
}

type Stream struct {
	Name, Icon   string
	Brings, Says string
	Hint         []string
	Health       runstatus.Health
	ToAll        bool
}

func (s *Stream) fails() bool { return s.Health == runstatus.HealthError }

type Standing string

const (
	Running  Standing = "Running"
	Starting Standing = "Starting"
	Queued   Standing = "Queue"
	Held     Standing = "Held"
	Over     Standing = "Over"
)

type Job struct {
	Key, Of, Why          string
	Stands                Standing
	Place                 int
	Stream, Hook, Trigger string
	Since                 string
	Knows                 []Known
	Says                  []string
	JustCame              time.Time
}

type Known struct{ What, Is string }

type Ended struct {
	Of, At string
	Health runstatus.Health
}

func (m *Model) automation(name string) *Automation {
	for _, a := range m.Automations {
		if a.Name == name {
			return a
		}
	}
	return nil
}

func (m *Model) stream(name string) *Stream {
	for _, s := range m.Streams {
		if s.Name == name {
			return s
		}
	}
	return &Stream{Name: name, Icon: edge.IconWave, Hint: []string{"It isn't installed"}, Health: runstatus.HealthError}
}

func (m *Model) jobs(are func(*Job) bool) (is []*Job) {
	for _, j := range m.Jobs {
		if j.Stands != Over && are(j) {
			is = append(is, j)
		}
	}
	return is
}

func brightest(jobs []*Job) *Job {
	for _, j := range jobs {
		if j.Stands == Running || j.Stands == Starting {
			return j
		}
	}
	if len(jobs) > 0 {
		return jobs[0]
	}
	return nil
}
