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

type figure struct {
	name   string
	unit   string
	margin margin
	of     func(*daemon) float64
}

func (f figure) values(daemons []*daemon, build string) []float64 {
	var values []float64
	for _, d := range daemons {
		if d.build == build {
			values = append(values, f.of(d))
		}
	}
	return values
}

func (m margin) exceeded(base, candidate []float64) bool {
	worstBase, bestCandidate := slices.Max(base), slices.Min(candidate)
	return bestCandidate > worstBase*(1+m.relative) && bestCandidate-worstBase > m.absolute
}

func (m margin) String() string {
	return fmt.Sprintf("%.0f%% and %g", m.relative*100, m.absolute)
}

func change(base, candidate []float64) string {
	if mean(base) == 0 {
		return "-"
	}
	percent := fmt.Sprintf("%+.0f%%", (mean(candidate)/mean(base)-1)*100)
	if percent == "-0%" || percent == "+0%" {
		return "0%"
	}
	return percent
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
		words[i] = fmt.Sprintf("%#.3g", v)
		if v >= 100 || v == 0 {
			words[i] = fmt.Sprintf("%.0f", v)
		}
	}
	return strings.Join(words, "  ")
}

func report(out io.Writer, figs []figure, daemons []*daemon) bool {
	table := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "\tbase\tcandidate\tchange\tregressed (if worse than both base daemons by)")
	var regressed []string
	for _, f := range figs {
		base, candidate := f.values(daemons, "base"), f.values(daemons, "candidate")
		verdict := "no"
		if f.margin.exceeded(base, candidate) {
			verdict = "YES"
			regressed = append(regressed, f.name)
		}
		fmt.Fprintf(table, "%s (%s)\t%s\t%s\t%s\t%s (%s)\n", f.name, f.unit, figures(base), figures(candidate), change(base, candidate), verdict, f.margin)
	}
	_ = table.Flush()
	if len(regressed) == 0 {
		fmt.Fprintln(out, "\nRegressed: no")
		return false
	}
	fmt.Fprintf(out, "\nRegressed: YES (%s)\n", strings.Join(regressed, "; "))
	return true
}
