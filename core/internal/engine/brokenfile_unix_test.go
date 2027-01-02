//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
)

func TestATimeThatComesWhileItsFileIsBrokenIsMissedLikeAnyOther(t *testing.T) {
	type mends = func(t *testing.T, a *App, file, whole string)
	becomes := func(edit func(whole string) string, trusted bool) mends {
		return func(t *testing.T, a *App, file, whole string) {
			writeFile(t, file, edit(whole))
			must(t, a.graph.settle(t.Context()))
			if trusted {
				must(t, a.TrustNow("sheet"))
			}
		}
	}
	asItWas := becomes(func(whole string) string { return whole }, false)
	withANote := func(whole string) string { return whole + "description: mended\n" }
	for what, c := range map[string]struct {
		staleness string
		mends     mends
		gaps      bool
		newest    string
	}{
		"it's as it was":                    {"100h", asItWas, true, "success"},
		"it's as it was, but it's too late": {"1ms", asItWas, true, "past the staleness window"},
		"it's mended and trusted anew":      {"100h", becomes(withANote, true), true, "success"},
		"it's mended and no longer trusted": {"100h", becomes(withANote, false), true, "it lost its trust"},
		"it has another schedule": {"100h", becomes(func(whole string) string {
			return strings.Replace(whole, "0 * * * *", "59 23 31 12 *", 1)
		}, true), true, "its schedule was edited"},
		"it's taken away": {"100h", func(t *testing.T, a *App, file, _ string) {
			must(t, os.RemoveAll(filepath.Dir(file)))
			must(t, a.graph.settle(t.Context()))
		}, false, "it was deleted"},
	} {
		for _, restarts := range []bool{false, true} {
			t.Run(what+map[bool]string{true: ", with a restart meanwhile"}[restarts], func(t *testing.T) {
				on := runsHourly(t, strings.Replace(hourly, "100h", c.staleness, 1))
				on.goes()
				on.at(hoursAgo(5).Add(-time.Minute))
				file := Hooks.file(on.a.Layout, "sheet")
				whole := mustRead(t, file)
				writeFile(t, file, "executable: [\n")
				must(t, on.a.graph.settle(t.Context()))
				on.at(hoursAgo(2).Add(time.Minute))
				if restarts {
					on.dies()
				}
				on.at(time.Now())
				on.at(time.Now())
				if runs := timesOf(t, on.a, "sheet"); len(runs) != 0 {
					t.Fatalf("on record while its file is broken: %q", runs)
				}
				c.mends(t, on.a, file, whole)
				for range 2 {
					on.at(time.Now())
					on.p.a.graph.Going.Wait()
				}
				runs := ok(history.List(on.a.Layout.History(), history.Filter{Hook: "sheet"}))(t)
				slices.SortFunc(runs, func(x, y history.Summary) int { return y.For.Compare(*x.For) })
				if len(runs) == 0 || !runs[0].For.Equal(hoursAgo(0)) || !strings.Contains(string(runs[0].Outcome)+": "+runs[0].Reason, c.newest) {
					t.Fatalf("on record for its newest time: %+v, want %q", runs, c.newest)
				}
				var older []string
				for _, r := range slices.Backward(runs[1:]) {
					older = append(older, r.For.Local().Format("15"))
				}
				if want := map[bool]string{true: hours(5, 4, 3, 2, 1)}[c.gaps]; strings.Join(older, " ") != want {
					t.Fatalf("on record besides: %q, want %q", older, want)
				}
			})
		}
	}
}
