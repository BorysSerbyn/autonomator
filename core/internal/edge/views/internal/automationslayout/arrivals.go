package automationslayout

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	aLegOfAll, aLegOfOne = 480, 420
	settlesFor           = 300
	comeTogetherWithin   = 200 * time.Millisecond
)

var pace = runstatus.FollowedPace{Slides: 420, Settles: 380, Steps: 450, Waiting: 3}

func (d *drawing) arrivals() {
	came := slices.DeleteFunc(slices.Clone(d.Jobs), func(j *Job) bool { return j.JustCame.IsZero() || !d.isOwn(j) })
	if len(came) == 0 {
		return
	}
	slices.SortStableFunc(came, func(a, b *Job) int { return b.JustCame.Compare(a.JustCame) })
	last := came[0]
	came = slices.DeleteFunc(came, func(j *Job) bool { return last.JustCame.Sub(j.JustCame) > comeTogetherWithin })
	is := runstatus.FollowedChange{Key: last.Key, At: last.JustCame.Local().Format(time.TimeOnly), Name: last.Of, What: last.Why, Here: "reached", Press: runstatus.FollowedAsked{Graph: d.Asked.Graph, Open: d.Asked.Open}}
	if others := len(came) - 1; others > 0 {
		is.What += ", and " + count(others, "1 more job", "%d more jobs")
	}
	d.Changes.Each = append(d.Changes.Each, is)
	d.Shown = &runstatus.FollowedShown{Key: is.Key, At: is.At, Name: is.Name, What: is.What, Reached: "Its job got to the dispatcher"}
	for _, j := range came {
		d.comes(&d.Shown.Play, j)
	}
}

func (d *drawing) comes(play *runstatus.FollowedPlay, j *Job) {
	leg, now := aLegOfAll, 0
	if d.Asked.Graph != "" {
		leg = aLegOfOne
	}
	for _, name := range d.wayOf(j) {
		if i := d.lineNamed(name); i >= 0 {
			play.Lights = append(play.Lights, runstatus.FollowedLight{Line: i, From: now, To: now + leg, Fades: now + leg})
			if !slices.Contains(play.Steps, now) {
				play.Steps = append(play.Steps, now)
			}
			now += leg
		}
	}
	if slices.ContainsFunc(d.Marks, func(m runstatus.FollowedMark) bool { return m.Key == jobKey(j) }) {
		play.Reach = append(play.Reach, runstatus.FollowedArrival{Key: jobKey(j), At: now})
	}
	if !slices.Contains(play.Turns, now) {
		play.Turns, play.Steps = append(play.Turns, now), append(play.Steps, now)
		slices.Sort(play.Turns)
	}
	slices.Sort(play.Steps)
	play.Steps, play.Took = slices.Compact(play.Steps), max(play.Took, now+settlesFor)
}

func (d *drawing) wayOf(j *Job) []string {
	if d.Asked.Graph != "" {
		trigger := j.Hook + "/" + j.Trigger
		if d.lineNamed("out of "+trigger) < 0 {
			trigger = j.Hook + "/" + folded
		}
		return []string{"into " + j.Stream + ">" + j.Hook, "along " + trigger, "out of " + trigger, "jobs of " + j.Hook}
	}
	row := j.Of
	if d.lineNamed("jobs of "+row) < 0 {
		row = folded
	}
	return []string{"into " + j.Stream + ">" + row, "jobs of " + row}
}
