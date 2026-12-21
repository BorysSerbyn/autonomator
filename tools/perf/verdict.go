package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
)

type margin struct {
	relative float64
	absolute float64
}

type measure struct {
	name      string
	unit      string
	margin    margin
	base      []float64
	candidate []float64
}

func (m *measure) add(d *daemon, value float64) {
	if d.build.isBase {
		m.base = append(m.base, value)
	} else {
		m.candidate = append(m.candidate, value)
	}
}

func (m measure) regressed() bool {
	worstBase, bestCandidate := slices.Max(m.base), slices.Min(m.candidate)
	return bestCandidate > worstBase*(1+m.margin.relative) && bestCandidate-worstBase > m.margin.absolute
}

func (m measure) change() string {
	base, candidate := mean(m.base), mean(m.candidate)
	if base == 0 {
		return "-"
	}
	return fmt.Sprintf("%+.0f%%", (candidate/base-1)*100)
}

func mean(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func median(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 0 {
		return (sorted[middle-1] + sorted[middle]) / 2
	}
	return sorted[middle]
}

func figures(values []float64) string {
	words := make([]string, len(values))
	for i, v := range values {
		words[i] = fmt.Sprintf("%.3g", v)
		if v >= 100 {
			words[i] = fmt.Sprintf("%.0f", v)
		}
	}
	return strings.Join(words, "  ")
}

func report(out io.Writer, measures []measure) bool {
	table := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "\tbase\tcandidate\tchange\tregressed (if worse than both base daemons by)")
	var regressed []string
	for _, m := range measures {
		verdict := "no"
		if m.regressed() {
			verdict = "YES"
			regressed = append(regressed, m.name)
		}
		fmt.Fprintf(table, "%s (%s)\t%s\t%s\t%s\t%s (%s)\n", m.name, m.unit, figures(m.base), figures(m.candidate), m.change(), verdict, m.margin)
	}
	_ = table.Flush()
	if len(regressed) == 0 {
		fmt.Fprintln(out, "\nRegressed: no")
		return false
	}
	fmt.Fprintf(out, "\nRegressed: YES (%s)\n", strings.Join(regressed, "; "))
	return true
}

func (m margin) String() string {
	return fmt.Sprintf("%.0f%% and %g", m.relative*100, m.absolute)
}
