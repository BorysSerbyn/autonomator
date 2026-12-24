package main

import (
	"bytes"
	"fmt"
	"os"
	"slices"
)

var columns = []struct {
	name, meaning string
	of            func(row window) float64
}{
	{"cpu", "CPU used since the row above, % of a core", func(row window) float64 { return row.cpuSeconds() / row.took().Seconds() * 100 }},
	{"mem", "memory, MB", func(row window) float64 { return float64(row.last().rssBytes) / megabyte }},
	{"disk", "written since the row above, less what the app's watchers read of it, KB. What the serve session and a read are sent counts too", func(row window) float64 { return row.toDisk() * megabyte / kilobyte }},
	{"upd", "updates the open app's status --watch got since the row above", window.updates},
	{"got", "the size of those updates, KB", func(row window) float64 { return row.updatesSize() * megabyte / kilobyte }},
	{"new", fmt.Sprintf("how many of the %d files dropped the open app shows", filesDropped), func(row window) float64 { return float64(row.last().dropped) }},
}

func writeTimeline(path, heading string, daemons []*daemon) error {
	var out bytes.Buffer
	fmt.Fprintf(&out, "%s\nb1 and b2 are the base daemons, c1 and c2 the candidate ones, and s is seconds. A blank line is where the next part begins.\n", heading)
	for _, c := range columns {
		fmt.Fprintf(&out, "%s: %s\n", c.name, c.meaning)
	}
	for _, d := range daemons {
		for i, b := range d.boots {
			if i == 0 {
				fmt.Fprintf(&out, "\n%s's boots, ms to the first full status and the CPU seconds of each:", d.short())
			}
			fmt.Fprintf(&out, "  %.0f/%.2f", b.milliseconds, b.cpuSeconds)
		}
	}
	fmt.Fprintf(&out, "\n\n%7s", "s")
	for _, c := range columns {
		for _, d := range daemons {
			fmt.Fprintf(&out, "%8s", c.name+"."+d.short())
		}
	}
	fmt.Fprintln(&out, "  part")
	parts := daemons[0].parts
	for p, part := range parts[:len(parts)-1] {
		fmt.Fprintln(&out)
		for i := 1; i < len(part.samples); i++ {
			fmt.Fprintf(&out, "%7.1f", part.samples[i].at.Seconds())
			for _, c := range columns {
				for _, d := range daemons {
					fmt.Fprintf(&out, "%8.1f", c.of(window{samples: d.parts[p].samples[i-1 : i+1]}))
				}
			}
			fmt.Fprintf(&out, "  %s\n", part.name)
		}
	}
	if slices.ContainsFunc(parts, func(p part) bool { return len(p.readings) > 0 }) {
		writeReadings(&out, daemons)
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func writeReadings(out *bytes.Buffer, daemons []*daemon) {
	fmt.Fprintf(out, "\nEvery read: when it was asked, and how long the answer took\n\n%7s%8s%6s  read, part\n", "s", "ms", "from")
	for p := range daemons[0].parts {
		for _, d := range daemons {
			for _, r := range d.parts[p].readings {
				fmt.Fprintf(out, "%7.1f%8.1f%6s  %s, %s\n", r.at.Seconds(), r.ms, d.short(), r.read, d.parts[p].name)
			}
		}
	}
}
