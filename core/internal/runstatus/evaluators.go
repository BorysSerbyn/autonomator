package runstatus

type Evaluators struct {
	WordsFrom float64  `json:"wordsFrom" desc:"WordsFrom is the zoom from which its Texts can be read: below it none is\nwritten, but a Title's Away is, where there is one."`
	Columns   []Column `json:"columns" desc:"Columns say what's drawn at each X, in one line across the top that\nstays there, at one size, however far the drawing is moved or zoomed."`
	Rows      []Row    `json:"rows" desc:"Rows are its lines from the top: each group's, and each thing's, read from\nits state on the left to its status on the right."`
	Head      Title    `json:"head" desc:"Head is the app's name and its status in words, beside its circle: the\nfirst of Nodes' Drawn."`
	State     []Mark   `json:"state" desc:"State are the pieces of state: each a dot, or a bar for all of a closed\nrow's."`
	Each      []Mark   `json:"each" desc:"Each is every evaluator but the things' statuses, which are the Nodes'\nDrawn. One without Words is drawn small, and one of a closed group's row\nstands for all of the group's."`
	Ends      []Mark   `json:"ends" desc:"Ends are where the status is told, besides the watch: the log and the\nnotifications."`
	Lines     []Flow   `json:"lines" desc:"Lines go from what's heard to what hears it, drawn under everything else."`
	Joints    []Point  `json:"joints" desc:"Joints are where lines meet, each a small dot."`
	Ran       RanWords `json:"ran"`
	Changes   []Change `json:"changes" desc:"Changes are the last ones that went through it, the newest first. To show\nwhat happens: play each whose Key wasn't in the message before, one after\nanother, and only the newest when they come faster than they can be\nplayed. On opening, play the newest that isn't Quiet. Whatever a change\nreaches keeps the look it had in the message before until its light\narrives."`
}

type Column struct {
	Title string  `json:"title"`
	Says  string  `json:"says" desc:"Says is what the column holds, written smaller under Title."`
	X     float64 `json:"x" desc:"X is its middle."`
}

type Row struct {
	Key    string   `json:"key" desc:"Key names it among the rows, whichever are open: a thing's is its node's."`
	Group  string   `json:"group,omitempty" desc:"Group is the Word of the legend entry it's in; absent for the clock's."`
	X      float64  `json:"x" desc:"X and Y are its top left corner: pointing or pressing anywhere in it, but\non a mark, is on the row."`
	Y      float64  `json:"y"`
	Width  float64  `json:"width"`
	Height float64  `json:"height"`
	Frame  *Frame   `json:"frame,omitempty" desc:"Frame is drawn around the open row."`
	Title  Title    `json:"title"`
	Press  *Press   `json:"press,omitempty" desc:"Press is what pressing it does; absent when that's nothing."`
	Label  string   `json:"label,omitempty" desc:"Label and Says are what to show where it's pointed at, Says a paragraph\neach; absent when there's nothing to add."`
	Says   []string `json:"says,omitempty"`
}

type Press struct {
	Flag string `json:"flag" jsonschema:"enum=hide,enum=show,enum=open" desc:"Flag is what status takes to draw it so: hide closes the group Word to\none line and show opens it, each in place of the other; open opens the\nrow of the thing Word, in place of any other, and with no Word closes it."`
	Word string `json:"word,omitempty"`
}

type Title struct {
	Icon  *Icon  `json:"icon,omitempty"`
	Arrow *Arrow `json:"arrow,omitempty"`
	Words []Text `json:"words,omitempty"`
	Away  *Title `json:"away,omitempty" desc:"Away is what to draw in its place below WordsFrom, with --tall."`
}

type Arrow struct {
	X    float64 `json:"x" desc:"X and Y are the centre of a small arrowhead without a line, Size wide:\npointing down when what it's on is Open, right when it's closed."`
	Y    float64 `json:"y"`
	Size float64 `json:"size"`
	Open bool    `json:"open,omitempty"`
}

type Text struct {
	Text  string  `json:"text"`
	X     float64 `json:"x" desc:"X is its left end, or what Align says, and Y its middle."`
	Y     float64 `json:"y"`
	Size  float64 `json:"size" desc:"Size is its font size."`
	Align string  `json:"align,omitempty" jsonschema:"enum=center,enum=right" desc:"Align is what of it is at X: its center or its right end; absent for its\nleft."`
	Bold  bool    `json:"bold,omitempty"`
	Faint bool    `json:"faint,omitempty" desc:"Faint is true for what's said beside something else, in a paler colour."`
}

type Mark struct {
	Key    string   `json:"key" desc:"Key names it among all that's drawn, as Lines and Changes do."`
	Group  string   `json:"group,omitempty" desc:"Group is the Word of the legend entry it's in; absent for the app's own."`
	X      float64  `json:"x" desc:"X and Y are its centre. Its ends are round: one as wide as high is a\ncircle."`
	Y      float64  `json:"y"`
	Width  float64  `json:"width"`
	Height float64  `json:"height"`
	Words  *Text    `json:"words,omitempty"`
	Label  string   `json:"label" desc:"Label and Says are what to show where it's pointed at, Says a paragraph\neach."`
	Says   []string `json:"says,omitempty"`
	Joined []int    `json:"joined,omitempty" desc:"Joined are the Lines to light where it's pointed at, with what they go\nbetween, by their places from 0: all that lead to it, and all it leads\nto, followed from one to the next. The rest dims."`
}

type Flow struct {
	From   string      `json:"from,omitempty" desc:"From and To are the Keys of what it goes between: marks, or nodes."`
	To     string      `json:"to,omitempty"`
	Points []LinePoint `json:"points" desc:"Points are its route: where it starts, and where each stretch of it ends."`
	Faint  bool        `json:"faint,omitempty" desc:"Faint is true for one drawn thinner and paler than the rest."`
	Unseen bool        `json:"unseen,omitempty" desc:"Unseen is true for one that isn't drawn, though what it goes between is\njoined by it all the same: only lights are seen along it."`
	Health Health      `json:"health,omitempty" jsonschema:"enum=error,enum=attention" desc:"Health is the colour it's drawn in over the rest, when what comes along\nit is a status that's red or yellow."`
}

type RanWords struct {
	New  string `json:"new" desc:"New, Same and Not are a last paragraph for where an evaluator is pointed\nat, by the last change played: its Fill was New, wasn't, or it had none."`
	Same string `json:"same"`
	Not  string `json:"not"`
}

type Change struct {
	Key     string `json:"key" desc:"Key names it: the same change has the same one in every message."`
	Quiet   bool   `json:"quiet,omitempty" desc:"Quiet is true for one with nothing new in it, such as a tick of the\nclock: played paler, leaving no mark, and never listed."`
	At      string `json:"at" desc:"At is the time it began, in words (\"14:01:36\")."`
	Name    string `json:"name" desc:"Name is the thing that changed, and What the part of it (\"whether it's\npaused\")."`
	What    string `json:"what"`
	Changed string `json:"changed" desc:"Changed, New and Same say what it did, each beside the mark it explains:\na piece of state, an evaluator that's filled, and one with a \"=\". New and\nSame are absent when no evaluator did that."`
	New     string `json:"new,omitempty"`
	Same    string `json:"same,omitempty"`
	Took    string `json:"took" desc:"Took says how many evaluators ran, and how long it really took."`
	Play    Play   `json:"play"`
}

type Play struct {
	Took     int       `json:"took" desc:"Took is how long it plays, slowed down to be seen. All its times are in\nmilliseconds from its start."`
	State    []string  `json:"state,omitempty" desc:"State are the Keys of the pieces of state that changed: they light up\nfirst."`
	Lights   []Light   `json:"lights,omitempty"`
	Fills    []Fill    `json:"fills,omitempty"`
	Statuses []Arrival `json:"statuses,omitempty" desc:"Statuses are the nodes whose status was worked out again."`
	Ends     []Arrival `json:"ends,omitempty" desc:"Ends are those told of it."`
	Turns    []int     `json:"turns,omitempty" desc:"Turns are when what stays in place looks different, each once and in\norder: between two of them only what moves has to be drawn again."`
	Steps    []int     `json:"steps,omitempty" desc:"Steps are the moments to show in place of all that moves, where less\nmotion is asked for, each once and in order: at each, a line is marked\nfrom when its light leaves."`
}

type Light struct {
	Line   int    `json:"line" desc:"Line is the one it runs along, by its place in Lines, from 0. The line\nstays marked in its colour until the next change that isn't Quiet."`
	From   int    `json:"from" desc:"From and To are when it leaves and arrives."`
	To     int    `json:"to"`
	Fades  int    `json:"fades,omitempty" desc:"Fades is when the line is unmarked again; absent when it stays marked."`
	Health Health `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its colour when it brings a status; absent when it brings\nanything else."`
}

type Fill struct {
	Evaluator string `json:"evaluator" desc:"Evaluator is the Key of the one that ran."`
	From      int    `json:"from" desc:"From and To are when it starts to fill, as the first light arrives, and\nwhen it's done."`
	To        int    `json:"to"`
	New       bool   `json:"new,omitempty" desc:"New is true when its output was new: it stays filled. Otherwise it\nempties, and has a \"=\" beside it."`
	Fades     int    `json:"fades,omitempty" desc:"Fades is when its \"=\" is gone again; absent when it stays."`
}

type Arrival struct {
	Key string `json:"key"`
	At  int    `json:"at"`
}
