package mainlooplayout_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/mainlooplayout"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	framesOfATurn = 90
	mostJolt      = 4.5
	mostArrowJolt = 8.0
	seen          = 0.05
)

func TestTheMainLoopTurnsSmoothlyInsideItsRoom(t *testing.T) {
	for _, room := range [][2]int{{300, 480}, {360, 640}, {390, 780}, {639, 500}, {640, 420}, {741, 620}, {1100, 700}, {2400, 1300}} {
		t.Run(fmt.Sprintf("%dx%d", room[0], room[1]), func(t *testing.T) {
			d := mainlooplayout.Draw(runstatus.FollowedAsked{Width: room[0], Height: room[1]})
			at := func(track runstatus.Track, frame int) float64 {
				if len(track) == 1 {
					return track[0]
				}
				if len(track) != d.Moments {
					t.Fatalf("a track has %d values for %d moments", len(track), d.Moments)
				}
				p := float64(frame) / framesOfATurn * float64(d.Moments-1)
				i := min(int(p), d.Moments-2)
				return track[i] + (track[i+1]-track[i])*(p-float64(i))
			}
			jolt := func(x, y runstatus.Track, frame int) float64 {
				bend := func(track runstatus.Track) float64 {
					return at(track, frame+1) - 2*at(track, frame) + at(track, frame-1)
				}
				return math.Hypot(bend(x), bend(y))
			}
			for frame := range framesOfATurn + 1 {
				for _, s := range d.Shapes {
					if s.Box == nil || at(s.Opacity, frame) == 0 {
						continue
					}
					x, y, width, height := at(s.Box.X, frame), at(s.Box.Y, frame), at(s.Box.Width, frame), at(s.Box.Height, frame)
					if x-width/2 < 0 || x+width/2 > float64(room[0]) || y-height/2 < 0 || y+height/2 > at(d.Height, frame) {
						t.Fatalf("at frame %d a %s box is cut off: %.1f,%.1f, %.1f by %.1f", frame, s.Box.Tone, x, y, width, height)
					}
					if s.Box.Outline != "" && frame > 0 && frame < framesOfATurn && jolt(s.Box.X, s.Box.Y, frame) > mostJolt {
						t.Errorf("at frame %d a %s box jolts by %.1f", frame, s.Box.Tone, jolt(s.Box.X, s.Box.Y, frame))
					}
				}
				if frame == 0 || frame == framesOfATurn {
					continue
				}
				for i, a := range d.Arrows {
					if at(a.Opacity, frame-1) < seen || at(a.Opacity, frame) < seen || at(a.Opacity, frame+1) < seen {
						continue
					}
					for _, end := range []runstatus.MainLoopPoint{a.Path[0], a.Path[3]} {
						if by := jolt(end.X, end.Y, frame); by > mostArrowJolt {
							t.Errorf("at frame %d arrow %d jolts by %.1f", frame, i, by)
						}
					}
				}
			}
		})
	}
}
