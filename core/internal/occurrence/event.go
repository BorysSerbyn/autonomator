package occurrence

import (
	"fmt"
	"reflect"
	"slices"
	"time"
)

type Event interface {
	at() time.Time
	id() string
	Key() string
	stored(origin string) string
	forText(id string) string
	missedText(id string, late time.Duration) (log, reason string)
}

type Observed struct {
	ID     string         `json:"id" desc:"ID identifies it among its stream's events: one seen before is\ndropped (a stream may print an event again; it acts once)."`
	Type   string         `json:"type" desc:"Type is what happened (meeting.started, email.received): what listens\nlistens for a type."`
	At     time.Time      `json:"at" desc:"At is when it happened (RFC 3339); when the stream gives none, when it\nwas printed. What listens drops an event older than its staleness."`
	Stream string         `json:"stream,omitempty" desc:"Stream is the stream it came from (set by the app)."`
	To     string         `json:"to,omitempty" desc:"To is the one hook it's for, by name, when its stream addresses it to\none: only that hook hears it."`
	Data   map[string]any `json:"data,omitempty" desc:"Data is what the stream says about it: outside data, never\ninstructions."`
	Heard  time.Time      `json:"-"`
	Parts  []Part         `json:"-"`
	Says   any            `json:"-"`
}

type Part struct {
	Name  string
	ToAny bool
}

func (e Observed) IsTheSame(as Observed) bool {
	return e.Stream == as.Stream && e.ID == as.ID && e.Type == as.Type && e.To == as.To && e.At.Equal(as.At) &&
		slices.Equal(e.Parts, as.Parts) && reflect.DeepEqual(e.Data, as.Data) && reflect.DeepEqual(e.Says, as.Says)
}

func (e Observed) Names(part string) bool {
	return slices.ContainsFunc(e.Parts, func(p Part) bool { return p.Name == part })
}

func (e Observed) Is(o Observed) bool { return e.ID == o.ID && e.Stream == o.Stream }

func (e Observed) Reaches(hook string) bool { return e.To == "" || e.To == hook }

func (e Observed) at() time.Time { return e.At }
func (e Observed) id() string    { return e.Stream + ":" + e.ID }
func (e Observed) Key() string   { return e.id() }

func (e Observed) stored(origin string) string { return origin }

func (e Observed) forText(id string) string { return "for " + id }

func (e Observed) missedText(id string, late time.Duration) (log, reason string) {
	return fmt.Sprintf("missed %s (%s late)", id, late.Round(time.Second)),
		fmt.Sprintf("not run: it waited for its turn until %s late, past its staleness", late.Round(time.Second))
}

func (e Observed) Map() map[string]any {
	m := map[string]any{"id": e.ID, "type": e.Type, "at": e.At.Format(time.RFC3339)}
	if e.Stream != "" {
		m["stream"] = e.Stream
	}
	if e.Data != nil {
		m["data"] = e.Data
	}
	return m
}

type Synthetic struct{ At time.Time }

func (e Synthetic) at() time.Time { return e.At }
func (e Synthetic) id() string    { return e.At.Format("2006-01-02T15:04:05") }
func (e Synthetic) Key() string   { return Key(e.At) }

func (e Synthetic) stored(origin string) string {
	if origin == OnEvent {
		return StoredClock
	}
	return origin
}

func (e Synthetic) forText(string) string { return "(due " + e.At.Format("Mon 15:04") + ")" }

func (e Synthetic) missedText(_ string, late time.Duration) (log, reason string) {
	due := e.At.Format("Mon 15:04")
	return fmt.Sprintf("missed its %s occurrence (%s late)", due, late.Round(time.Minute)),
		fmt.Sprintf("not run at %s (computer asleep or off?); %s late is past the staleness window", due, late.Round(time.Minute))
}

func Key(t time.Time) string { return t.UTC().Format(time.RFC3339) }
