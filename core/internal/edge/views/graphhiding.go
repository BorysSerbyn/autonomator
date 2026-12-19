package views

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var hiddenByDefault = []string{string(runstatus.KindGatherer), string(runstatus.KindStatusReactor), kindlessWord}

type Hiding struct{ Hide, Show []string }

func (h Hiding) Check(detail runstatus.Detail) error {
	if detail != runstatus.DetailGraph && len(h.Hide)+len(h.Show) > 0 {
		return errors.New("--hide and --show go with --detail graph")
	}
	words := kindWords()
	for _, word := range slices.Concat(h.Hide, h.Show) {
		if !slices.Contains(words, word) {
			return fmt.Errorf("%q isn't a kind the graph can hide: one of %s", word, strings.Join(words, ", "))
		}
		if slices.Contains(h.Hide, word) && slices.Contains(h.Show, word) {
			return fmt.Errorf("%q is both hidden and shown", word)
		}
	}
	return nil
}

func (h Hiding) hides(word string) bool {
	return word != "" && (slices.Contains(h.Hide, word) || slices.Contains(hiddenByDefault, word) && !slices.Contains(h.Show, word))
}

func kindWords() []string {
	var words []string
	for _, kind := range runstatus.Kinds {
		for section := range shownWords {
			if w := graphKind(runstatus.Node{Kind: kind, Target: runstatus.Target{Section: section}}).Word; w != "" && !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	return slices.Sorted(slices.Values(words))
}

func legendOf(nodes []runstatus.Node, h Hiding) ([]runstatus.LegendKind, map[string]bool) {
	var legend []runstatus.LegendKind
	hidden := map[string]bool{}
	head := graphKind(nodes[0]).Word
	for _, n := range nodes {
		kind := graphKind(n)
		if kind.Word == head {
			kind.Word = ""
		}
		kind.Shown = !h.hides(kind.Word)
		hidden[n.Key] = !kind.Shown
		if !slices.Contains(legend, kind) {
			legend = append(legend, kind)
		}
	}
	return legend, hidden
}

func showsHidden(head *runstatus.Node, nodes []runstatus.Node, hidden map[string]bool) {
	for _, n := range nodes {
		if hidden[n.Key] {
			head.Problems = append(head.Problems, n.Problems...)
		}
	}
	for _, p := range head.Problems {
		if p.Health == runstatus.HealthError || head.Health != runstatus.HealthError {
			head.Health = p.Health
		}
	}
}
