package runstatus

import (
	"github.com/invopop/jsonschema"

	"github.com/BorysSerbyn/autonomator/core/internal/icons"
)

type FollowedAsked struct {
	Graph  string   `json:"graph,omitempty" desc:"Graph is which one to draw, by the Word in the legend; absent for all of\nthem folded up in one."`
	Open   []string `json:"open,omitempty" desc:"Open are what's opened in any of them, by the words a press gives."`
	Change string   `json:"change,omitempty" desc:"Change is the Key of the change to show; absent for the last one that\nreached the graph's end, as is one that never came into it."`
	Width  int      `json:"width,omitempty" desc:"Width and Height are the room there is for all of the page, the legend\nand the changes included. Absent from what's given to ask next: the\npage adds its own."`
	Height int      `json:"height,omitempty"`
}

type Followed struct {
	Asked    FollowedAsked     `json:"asked" desc:"Asked is what this answers."`
	Page     FollowedPage      `json:"page"`
	Title    string            `json:"title" desc:"Title heads the legend, where it's a column."`
	Graphs   []FollowedGraph   `json:"graphs" desc:"Graphs are the legend: everything first, then each thing that's followed."`
	Width    float64           `json:"width" desc:"Width and Height are the drawing's own size. It's drawn as it is, in the\nmiddle of Page.Drawing where it's narrower, and scrolled down where\nit's higher."`
	Height   float64           `json:"height"`
	Stays    float64           `json:"stays,omitempty" desc:"Stays is how far whatever Stays goes along as the rest is scrolled: by as\nmuch as that, up to this."`
	Reveal   *FollowedSpan     `json:"reveal,omitempty" desc:"Reveal is the open row: scrolled to once it's opened, if it's out of view."`
	Headings []FollowedHeading `json:"headings,omitempty" desc:"Headings are written across the top, in a band Page.Headings high that\nstays there."`
	Frames   []Frame           `json:"frames,omitempty"`
	Rows     []FollowedRow     `json:"rows,omitempty" desc:"Rows can be pointed at and pressed as a whole, wherever no mark is."`
	Lines    []FollowedLine    `json:"lines" desc:"Lines go from what's heard to what hears it, drawn under the Marks."`
	Joints   []FollowedPoint   `json:"joints,omitempty" desc:"Joints are where lines meet, each a small dot."`
	Marks    []FollowedMark    `json:"marks" desc:"Marks are drawn in this order, then the Icons, then the Texts."`
	Icons    []FollowedIcon    `json:"icons,omitempty"`
	Texts    []FollowedText    `json:"texts,omitempty"`
	Shown    *FollowedShown    `json:"shown,omitempty" desc:"Shown is the change it's drawn for; absent while there's none."`
	Quiet    *FollowedShown    `json:"quiet,omitempty" desc:"Quiet is the newest change of all, when it did nothing to what's shown,\nsuch as a tick of the clock: played paler, over the same drawing, and\nleaving no mark."`
	Changes  FollowedChanges   `json:"changes"`
	Pace     FollowedPace      `json:"pace"`
}

type FollowedPace struct {
	Slides  int `json:"slides" desc:"Slides is how long everything takes to move to where it is in another\ndrawing. All but Waiting are in milliseconds."`
	Settles int `json:"settles" desc:"Settles is how long a graph that was just gone to is shown before its\nchange plays."`
	Steps   int `json:"steps" desc:"Steps is how long each of a play's Steps is shown."`
	Passes  int `json:"passes" desc:"Passes is how long the legend shows a change that never came into this\ngraph."`
	Rings   int `json:"rings" desc:"Rings is how long a ring takes to spread from the state that changed, and\nfrom the app."`
	Turns   int `json:"turns" desc:"Turns is how long one takes to spread from a status."`
	Glows   int `json:"glows" desc:"Glows is how long an end that's reached glows."`
	Waiting int `json:"waiting" desc:"Waiting is how many changes wait to be played at most: once there are\nmore, only the newest does."`
}

type FollowedPage struct {
	Drawing  Frame   `json:"drawing" desc:"Drawing is where the drawing goes on the page, its headings included."`
	Headings float64 `json:"headings" desc:"Headings is how high the band of them is; what's below it scrolls."`
	Legend   Frame   `json:"legend" desc:"Legend, and Changes, aren't shown at all where they have no Height."`
	As       string  `json:"as" jsonschema:"enum=names,enum=icons,enum=column,enum=path" desc:"As is what the legend is: names, on one line; path, on one line too, each\ngraph inside the one before it; icons, on one line, with\nthe name of the graph that's drawn; or a column, of an icon, a name and\nwhat it Says each."`
	Changes  Frame   `json:"changes"`
	Listed   bool    `json:"listed,omitempty" desc:"Listed is true when the changes are a list that's always open; otherwise\nthey're one line, and the list opens over the drawing."`
}

type FollowedGraph struct {
	GraphKind
	Word   string        `json:"word"`
	Says   string        `json:"says" desc:"Says is what's shown at its end now, in a few words."`
	Health Health        `json:"health,omitempty" desc:"Health is the status's own; nothing else that's followed has one."`
	Here   bool          `json:"here,omitempty" desc:"Here is true for the one that's drawn."`
	Press  FollowedAsked `json:"press" desc:"Press is what to ask to draw it."`
}

type FollowedSpan struct {
	Y      float64 `json:"y"`
	Height float64 `json:"height"`
}

type FollowedHeading struct {
	Title string         `json:"title"`
	Says  string         `json:"says,omitempty" desc:"Says is written smaller under it."`
	X     float64        `json:"x" desc:"X is its middle, in the drawing."`
	Press *FollowedAsked `json:"press,omitempty" desc:"Press is what pressing it asks for; absent when that's nothing."`
}

type FollowedRow struct {
	Key    string         `json:"key"`
	X      float64        `json:"x" desc:"X and Y are its top left corner."`
	Y      float64        `json:"y"`
	Width  float64        `json:"width"`
	Height float64        `json:"height"`
	Head   float64        `json:"head,omitempty" desc:"Head is how much of an open one's height is its own line; absent when\nit's all of it."`
	Arrow  *Point         `json:"arrow,omitempty" desc:"Arrow is the middle of a small arrowhead: to the right, or down when it's\nOpen."`
	Open   bool           `json:"open,omitempty"`
	Press  *FollowedAsked `json:"press,omitempty"`
	Hint
}

type Hint struct {
	Label  string   `json:"label,omitempty" desc:"Label and Says are what to show where it's pointed at, Says a paragraph\neach."`
	Says   []string `json:"says,omitempty"`
	Ran    string   `json:"ran,omitempty" desc:"Ran is one more paragraph, on what the change shown did there: said once\nit's been played."`
	Does   string   `json:"does,omitempty" desc:"Does is the last paragraph, on what pressing it does."`
	Joined []int    `json:"joined,omitempty" desc:"Joined are the Lines to light where it's pointed at, with what they go\nbetween, by their places from 0: all that lead to it, and all it leads\nto. The rest dims."`
	With   []string `json:"with,omitempty" desc:"With are the Keys of other marks to light with it."`
	Leads  []string `json:"leads,omitempty" desc:"Leads are the Words of the graphs it leads to: the rest of the legend\ndims. Absent when it's all of them."`
}

type FollowedLine struct {
	From   string          `json:"from" desc:"From and To are the Keys of the marks it goes between."`
	To     string          `json:"to"`
	Points []FollowedPoint `json:"points" desc:"Points are its route: where it starts, and where each stretch of it ends."`
	Width  float64         `json:"width"`
	Faint  bool            `json:"faint,omitempty" desc:"Faint is true for one paler than the rest."`
	Tone   string          `json:"tone,omitempty" jsonschema:"enum=accent" desc:"Tone is its colour, when it isn't that of a plain line; with Faint, half\nas strong."`
	Dashed bool            `json:"dashed,omitempty" desc:"Dashed is true for one that isn't heard: what's at its start caused what's\nat its end. It ends in an arrowhead."`
	Unseen bool            `json:"unseen,omitempty" desc:"Unseen is true for one that's drawn only where something it joins is\npointed at, and as a light runs along it."`
	Health Health          `json:"health,omitempty" jsonschema:"enum=error,enum=attention" desc:"Health is the colour it's drawn in when it brings a status that's red or\nyellow."`
}

type FollowedPoint struct {
	LinePoint
	Turn  float64 `json:"turn,omitempty" desc:"Turn is the radius to round the corner here with, or half the shorter of\nits two sides if that's less."`
	Stays bool    `json:"stays,omitempty" desc:"Stays is true for what comes along as the drawing is scrolled."`
}

type FollowedMark struct {
	Key     string         `json:"key" desc:"Key names it in every drawing: a mark that's in two of them is the same\nthing."`
	Was     []string       `json:"was,omitempty" desc:"Was are the Keys of what may have stood for it in the drawing before, when\nit wasn't there itself: it slides from the first that was."`
	Of      string         `json:"of,omitempty" desc:"Of is the mark it's part of: it dims with that one."`
	Row     string         `json:"row,omitempty" desc:"Row is the Key of the row it's in."`
	Kind    string         `json:"kind" jsonschema:"enum=state,enum=told,enum=evaluator,enum=status,enum=app,enum=end,enum=reached,enum=box" desc:"Kind is what it looks like, at first and as a change comes through.\nstate: grey, and blue once it has changed.\ntold: a small empty circle, filled once it's reached.\nevaluator: an outline that fills while it runs, and stays filled if what\nit worked out was new; it has a \"=\" beside it if it wasn't.\nstatus: a disc in the colour of its Health.\napp: a ring in that colour, with its Icon in it.\nend: a card, outlined once it's reached.\nreached: not there until it's reached, then a pale blue over what's under\nit.\nbox: only a box in its Colour."`
	X       float64        `json:"x" desc:"X and Y are its centre."`
	Y       float64        `json:"y"`
	Width   float64        `json:"width"`
	Height  float64        `json:"height"`
	Radius  *float64       `json:"radius,omitempty" desc:"Radius is its corners'; absent for half its shorter side."`
	Down    bool           `json:"down,omitempty" desc:"Down is true for an evaluator that fills from the top, not from the left."`
	Colour  string         `json:"colour,omitempty" jsonschema:"enum=page,enum=paper,enum=faint,enum=third,enum=soft,enum=accent,enum=attention,enum=error,enum=ok,enum=none" desc:"Colour is a box's, soft a light accent; absent for one that's only there to be pointed at, or\nto be moved with."`
	Outline string         `json:"outline,omitempty" jsonschema:"enum=line,enum=faint,enum=third,enum=accent,enum=error" desc:"Outline is the colour of the line around a box, Dashed or not; absent for\nnone, but around paper."`
	Under   bool           `json:"under,omitempty" desc:"Under is true for one that's drawn below the Lines."`
	Pale    bool           `json:"pale,omitempty" desc:"Pale is true for a Colour that lets most of what's under it through."`
	Health  Health         `json:"health,omitempty"`
	Dashed  bool           `json:"dashed,omitempty" desc:"Dashed is true for what's drawn in full in another graph: its outline is\ndashed, and a status has one around it."`
	Stays   bool           `json:"stays,omitempty"`
	Press   *FollowedAsked `json:"press,omitempty"`
	Opens   *Target        `json:"opens,omitempty" desc:"Opens is the page pressing it goes to, when it's one of the app's."`
	Hint
}

type FollowedIcon struct {
	Name  string  `json:"name" desc:"Name is one of those of a Graph's Icon."`
	X     float64 `json:"x" desc:"X and Y are its middle."`
	Y     float64 `json:"y"`
	Size  float64 `json:"size"`
	Tone  string  `json:"tone,omitempty" jsonschema:"enum=second,enum=third,enum=accent,enum=ok,enum=paper,enum=onAccent"`
	Of    string  `json:"of,omitempty" desc:"Of is the mark or the row it's part of: it moves and dims with it."`
	Stays bool    `json:"stays,omitempty"`
}

func (FollowedIcon) JSONSchemaExtend(s *jsonschema.Schema) { icons.OnlyNamed(s, "name") }

type FollowedText struct {
	Key     string  `json:"key,omitempty" desc:"Key names it in every drawing, when it can say something else in the next:\nuntil what it's Of is reached, it says what it said in the one before."`
	Text    string  `json:"text"`
	X       float64 `json:"x" desc:"X is its left end, or what Align says, and Y its middle."`
	Y       float64 `json:"y"`
	Size    float64 `json:"size"`
	Align   string  `json:"align,omitempty" jsonschema:"enum=center,enum=right" desc:"Align is what of it is at X: its center or its right end; absent for its\nleft."`
	Bold    bool    `json:"bold,omitempty"`
	Tone    string  `json:"tone,omitempty" jsonschema:"enum=second,enum=third,enum=accent,enum=onAccent,enum=error" desc:"Tone is its colour, when it isn't that of plain text."`
	Upright bool    `json:"upright,omitempty" desc:"Upright is true for one that's read from the bottom to the top."`
	Of      string  `json:"of,omitempty" desc:"Of is the mark or the row it's part of: it moves and dims with it."`
	Stays   bool    `json:"stays,omitempty"`
}

type FollowedShown struct {
	Key     string            `json:"key"`
	At      string            `json:"at" desc:"At is the time it began, in words (\"14:01:36\")."`
	Name    string            `json:"name" desc:"Name is the thing that changed, and What the part of it (\"whether it's\npaused\")."`
	What    string            `json:"what"`
	Changed string            `json:"changed" desc:"Changed, New and Same say what it did, each beside the mark it explains:\na piece of state, an evaluator that's filled, and one with a \"=\". New and\nSame are absent when no evaluator did that."`
	New     string            `json:"new,omitempty"`
	Same    string            `json:"same,omitempty"`
	Took    string            `json:"took" desc:"Took says how many evaluators ran, and how long it really took."`
	Reached string            `json:"reached" desc:"Reached is what to say before Ends (\"It changed\"), or instead of them when\nthere are none."`
	Ends    []FollowedReached `json:"ends,omitempty" desc:"Ends are what it changed of all that's followed."`
	Play    FollowedPlay      `json:"play"`
}

type FollowedReached struct {
	Title string        `json:"title"`
	Here  bool          `json:"here,omitempty"`
	Press FollowedAsked `json:"press" desc:"Press is what to ask to see the same change there."`
}

type FollowedPlay struct {
	Took   int               `json:"took" desc:"Took is how long it plays, slowed down to be seen. All its times are in\nmilliseconds from its start."`
	State  []string          `json:"state,omitempty" desc:"State are the Keys of the state that changed: it lights up as it Begins."`
	Begins int               `json:"begins,omitempty" desc:"Begins is when State lights up: later than 0 where what caused the change\nis seen first."`
	Lights []FollowedLight   `json:"lights,omitempty"`
	Fills  []FollowedFill    `json:"fills,omitempty"`
	Reach  []FollowedArrival `json:"reach,omitempty" desc:"Reach are the other marks it got to, and when: until then each looks as it\ndid in the drawing before."`
	Graphs []FollowedArrival `json:"graphs,omitempty" desc:"Graphs are those it came into, by their Words: a dot in the legend for\none whose end it reached, and a \"=\" for one where it changed nothing."`
	Turns  []int             `json:"turns,omitempty" desc:"Turns are when what stays in place looks different, each once and in\norder: between two of them only what moves has to be drawn again."`
	Steps  []int             `json:"steps,omitempty" desc:"Steps are the moments to show in place of all that moves, where less\nmotion is asked for, each once and in order: at each, a line is marked\nfrom when its light leaves."`
}

type FollowedLight struct {
	Line   int    `json:"line" desc:"Line is the one it runs along, by its place in Lines, from 0. The line\nstays marked in its colour until another change is shown."`
	From   int    `json:"from" desc:"From and To are when it leaves and arrives."`
	To     int    `json:"to"`
	Fades  int    `json:"fades,omitempty" desc:"Fades is when the line is unmarked again; absent when it stays marked."`
	Health Health `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its colour when it brings a status; absent when it brings\nanything else."`
}

type FollowedFill struct {
	Mark  string `json:"mark" desc:"Mark is the Key of the evaluator that ran."`
	From  int    `json:"from" desc:"From and To are when it starts to fill, as the first light arrives, and\nwhen it's done."`
	To    int    `json:"to"`
	New   bool   `json:"new,omitempty" desc:"New is true when its output was new: it stays filled. Otherwise it\nempties, and has a \"=\" beside it."`
	Fades int    `json:"fades,omitempty" desc:"Fades is when nothing of it is seen any more; absent when it stays."`
}

type FollowedArrival struct {
	Key  string `json:"key"`
	At   int    `json:"at"`
	Same bool   `json:"same,omitempty" desc:"Same is true for a graph it came into and changed nothing of."`
}

type FollowedChanges struct {
	Title  string           `json:"title" desc:"Title heads the list, and Latest is the button that opens it where it isn't\nalways open."`
	Latest string           `json:"latest"`
	None   string           `json:"none,omitempty" desc:"None is what to say while there's nothing to list."`
	Each   []FollowedChange `json:"each" desc:"Each is a change there's to list, the newest first. To show what happens,\nplay each whose Key wasn't in the drawing before, the oldest first: ask\nfor it with its Press, and only for the newest when they come faster than\nthey can be played. One that never came into this graph (no Here) isn't\nplayed: only its Graphs are shown in the legend for a moment."`
	Others string           `json:"others,omitempty" desc:"Others says how many of Each came in here and changed nothing: they're\nlisted once it's pressed, and Fewer is said instead."`
	Fewer  string           `json:"fewer,omitempty"`
}

type FollowedChange struct {
	Key    string            `json:"key"`
	At     string            `json:"at"`
	Name   string            `json:"name"`
	What   string            `json:"what"`
	Here   string            `json:"here,omitempty" jsonschema:"enum=reached,enum=same" desc:"Here is what it did in this graph: it reached its end, or came in and left\nit the same. Absent when it never came in."`
	Graphs []FollowedArrival `json:"graphs,omitempty" desc:"Graphs are those it came into, as in Play."`
	Press  FollowedAsked     `json:"press"`
}
