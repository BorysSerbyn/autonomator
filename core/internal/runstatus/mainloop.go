package runstatus

import (
	"github.com/invopop/jsonschema"

	"github.com/BorysSerbyn/autonomator/core/internal/icons"
)

type MainLoop struct {
	Asked   FollowedAsked   `json:"asked" desc:"Asked is what this answers."`
	Moments int             `json:"moments" desc:"Moments is how many there are from the first of Views to the second, both\nincluded, evenly spaced. Each Track has a value for every one of them, or\na single one if it never changes. What's shown between two moments is as\nfar between their values."`
	Views   []GraphKind     `json:"views" desc:"Views are the two it turns into each other: the first is shown at first."`
	Says    string          `json:"says" desc:"Says is what it shows, for who can't see it."`
	Height  Track           `json:"height" desc:"Height is the drawing's own. It's as wide as what was asked, and scrolled\ndown where it's higher than that."`
	Tints   []MainLoopLine  `json:"tints" desc:"Tints are at the very back: each is filled, not drawn as a line."`
	Light   MainLoopLight   `json:"light"`
	Bands   []MainLoopLine  `json:"bands" desc:"Bands are wide lines drawn over the light as one layer, which as a whole is\nhalf see-through: two that cross don't darken each other."`
	Arrows  []MainLoopLine  `json:"arrows" desc:"Arrows are drawn over the bands, each with a tip at its end."`
	Shapes  []MainLoopShape `json:"shapes" desc:"Shapes are drawn over the arrows, in this order."`
	Pace    MainLoopPace    `json:"pace"`
}

type Track []float64

var mainLoopTones = []any{
	"writer", "state", "dispatcher", "outside", "middle",
	"writerPale", "statePale", "dispatcherPale", "outsidePale", "middlePale",
	"writerVeil", "stateVeil", "dispatcherVeil", "outsideVeil", "middleVeil",
	"page", "paper", "line", "text", "second", "onMiddle", "onMiddleSoft",
}

func inTones(s *jsonschema.Schema, properties ...string) {
	for _, name := range properties {
		if p, ok := s.Properties.Get(name); ok {
			p.Enum = mainLoopTones
		}
	}
}

type MainLoopLight struct {
	X       float64 `json:"x" desc:"X and Y are the centre of a faint dot with the app's status."`
	Y       float64 `json:"y"`
	Radius  float64 `json:"radius"`
	Opacity Track   `json:"opacity"`
	Does    string  `json:"does" desc:"Does is what pressing it does, which is showing the view graph. It's the\nlast paragraph where it's pointed at, after what the menu says of the\nstatus. It can be pointed at and pressed once it's all there."`
}

type MainLoopLine struct {
	Path    []MainLoopPoint `json:"path" desc:"Path has round ends and corners. It's where it starts, and then three points for each piece of it: a\nBézier curve's two controls and its end."`
	Width   Track           `json:"width,omitempty"`
	From    string          `json:"from" desc:"From and To are the tones it goes from and to, evenly, along Along."`
	To      string          `json:"to"`
	Along   []MainLoopPoint `json:"along" desc:"Along is where its colour starts to change, and where it's done."`
	Starts  Track           `json:"starts" desc:"Starts and Ends are how much of To is in its colour at either end of Along."`
	Ends    Track           `json:"ends"`
	Opacity Track           `json:"opacity"`
	Both    bool            `json:"both,omitempty" desc:"Both is true for an arrow with a tip at its start too."`
}

func (MainLoopLine) JSONSchemaExtend(s *jsonschema.Schema) { inTones(s, "from", "to") }

type MainLoopPoint struct {
	X Track `json:"x"`
	Y Track `json:"y"`
}

type MainLoopShape struct {
	Box     *MainLoopBox  `json:"box,omitempty" desc:"Box, Icon or Text is what it is."`
	Icon    *MainLoopIcon `json:"icon,omitempty"`
	Text    *MainLoopText `json:"text,omitempty"`
	Opacity Track         `json:"opacity"`
}

type MainLoopBox struct {
	X       Track  `json:"x" desc:"X and Y are its centre."`
	Y       Track  `json:"y"`
	Width   Track  `json:"width"`
	Height  Track  `json:"height"`
	Radius  Track  `json:"radius" desc:"Radius is its corners'."`
	Tone    string `json:"tone"`
	Outline string `json:"outline,omitempty" desc:"Outline is the tone of the line around it; absent for none."`
}

func (MainLoopBox) JSONSchemaExtend(s *jsonschema.Schema) { inTones(s, "tone", "outline") }

type MainLoopIcon struct {
	Name string  `json:"name" desc:"Name is one of those of a Graph's Icon."`
	X    Track   `json:"x" desc:"X and Y are its middle."`
	Y    Track   `json:"y"`
	Size float64 `json:"size"`
	Tone string  `json:"tone"`
}

func (MainLoopIcon) JSONSchemaExtend(s *jsonschema.Schema) {
	icons.OnlyNamed(s, "name")
	inTones(s, "tone")
}

type MainLoopText struct {
	Text  string `json:"text"`
	X     Track  `json:"x" desc:"X is the point of it that Align says, and Y its middle."`
	Y     Track  `json:"y"`
	Size  Track  `json:"size"`
	Align Track  `json:"align" desc:"Align is which part of its width is at X: 0 is its left end, 0.5 its middle\nand 1 its right end."`
	Bold  bool   `json:"bold,omitempty"`
	Tone  string `json:"tone"`
}

func (MainLoopText) JSONSchemaExtend(s *jsonschema.Schema) { inTones(s, "tone") }

type MainLoopPace struct {
	Takes   int     `json:"takes" desc:"Takes is how long turning takes at full speed, and Ramp how long it takes\nto come from Starts of it, from standing still, to all of it. All are in\nmilliseconds but Starts and Dims."`
	Ramp    int     `json:"ramp"`
	Starts  float64 `json:"starts"`
	Smooths int     `json:"smooths" desc:"Smooths is how slowly its speed follows, twice in a row: each time by the\npart of the difference that a frame is of this. Turning round halfway\nonly changes where it goes: its speed and the ramp go on."`
	Longest int     `json:"longest" desc:"Longest is the most one frame counts for."`
	Fades   int     `json:"fades" desc:"Fades is how long the other view fades in instead, where less motion is\nasked for."`
	Pulses  int     `json:"pulses" desc:"Pulses is how long the light takes to go to Dims of itself, and as long\nback, while an automation runs."`
	Dims    float64 `json:"dims"`
}
