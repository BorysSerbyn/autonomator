package evaluatorlayout

import "github.com/BorysSerbyn/autonomator/core/internal/runstatus"

func (l *Laid) joins() {
	leaving, arriving := map[string][]int{}, map[string][]int{}
	for i, f := range l.Lines {
		leaving[f.From], arriving[f.To] = append(leaving[f.From], i), append(arriving[f.To], i)
	}
	joined := func(key string) []int {
		return eachOnce(append(
			followed(key, leaving, func(line int) string { return l.Lines[line].To }),
			followed(key, arriving, func(line int) string { return l.Lines[line].From })...))
	}
	for _, marks := range [][]runstatus.Mark{l.State, l.Each, l.Ends} {
		for i := range marks {
			marks[i].Joined = joined(marks[i].Key)
		}
	}
	for key, at := range l.Statuses {
		at.Joined = joined(key)
		l.Statuses[key] = at
	}
}

func followed(key string, lines map[string][]int, leadsTo func(line int) string) (each []int) {
	been := map[string]bool{"": true, key: true}
	for next := []string{key}; len(next) > 0; next = next[1:] {
		for _, line := range lines[next[0]] {
			each = append(each, line)
			if to := leadsTo(line); !been[to] {
				been[to], next = true, append(next, to)
			}
		}
	}
	return each
}
