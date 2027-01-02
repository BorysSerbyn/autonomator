package runstatus

import (
	"github.com/invopop/jsonschema"

	"github.com/BorysSerbyn/autonomator/core/internal/icons"
)

type MainLoop struct {
	Asked   FollowedAsked           `json:"asked" desc:"Asked is what this answers."`
	Foot    int                     `json:"foot" desc:"Foot is how much of the height asked for is kept free below the drawing, for\nthe button that turns it."`
	Views   []GraphKind             `json:"views" desc:"Views are the two it turns into each other: the first is shown at first. Each\nTrack has a value for every moment from the first to the second, both\nincluded, evenly spaced, or a single one if it never changes. What's shown\nbetween two moments is as far between their values."`
	Says    string                  `json:"says" desc:"Says is what it shows, for who can't see it."`
	Height  Track                   `json:"height" desc:"Height is the drawing's own. It's as wide as what was asked, and scrolled\ndown where it's higher than what's left above Foot."`
	Tints   []MainLoopLine          `json:"tints" desc:"Tints are at the very back: each is filled, not drawn as a line."`
	Light   MainLoopLight           `json:"light"`
	Bands   []MainLoopLine          `json:"bands" desc:"Bands are wide lines drawn over the light as one layer, which as a whole is\nas see-through as Veil says: two that cross don't darken each other."`
	Arrows  []MainLoopLine          `json:"arrows" desc:"Arrows are drawn over the bands, each with a tip at its end."`
	Shapes  []MainLoopShape         `json:"shapes" desc:"Shapes are drawn over the arrows, in this order."`
	Pace    MainLoopPace            `json:"pace"`
	Tones   map[string]MainLoopTone `json:"tones" desc:"Tones are its colours, by the names that the rest gives: also page, which is\nbehind it all, button, and green, yellow, red and grey, the light's."`
	Veil    float64                 `json:"veil" desc:"Veil is how much the layer of Bands shows."`
	Outline float64                 `json:"outline" desc:"Outline is how thick the line around a box is."`
	Tip     MainLoopTip             `json:"tip" desc:"Tip is an arrow's, in the colour that the arrow has there."`
}

type Track []float64

type MainLoopTone struct {
	Light string `json:"light" desc:"Light and Dark are the colour in each theme: #rrggbb, or #rrggbbaa for one that's\nsee-through."`
	Dark  string `json:"dark"`
}

type MainLoopTip struct {
	Corners []Point `json:"corners" desc:"Corners are the tip's, from the arrow's end, where the arrow goes along X."`
	Outline float64 `json:"outline" desc:"Outline is how thick the line around it is, in its own colour and with round\ncorners."`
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

type MainLoopIcon struct {
	Name string  `json:"name" desc:"Name is one of those of a Graph's Icon."`
	X    Track   `json:"x" desc:"X and Y are its middle."`
	Y    Track   `json:"y"`
	Size float64 `json:"size"`
	Tone string  `json:"tone"`
}

func (MainLoopIcon) JSONSchemaExtend(s *jsonschema.Schema) { icons.OnlyNamed(s, "name") }

type MainLoopText struct {
	Text  string `json:"text"`
	X     Track  `json:"x" desc:"X is the point of it that Align says, and Y its middle."`
	Y     Track  `json:"y"`
	Size  Track  `json:"size"`
	Align Track  `json:"align" desc:"Align is which part of its width is at X: 0 is its left end, 0.5 its middle\nand 1 its right end."`
	Bold  bool   `json:"bold,omitempty"`
	Tone  string `json:"tone"`
}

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
