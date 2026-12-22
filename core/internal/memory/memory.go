package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

type Memory struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Hook string `json:"routine" desc:"Hook is the name of what it's for."`
}

func Of(hook, text string) Memory {
	sum := sha256.Sum256([]byte(hook + "\x00" + text))
	return Memory{ID: hex.EncodeToString(sum[:])[:6], Text: text, Hook: hook}
}

type List []string

func Cleaned(texts []string) List {
	var out List
	for _, text := range texts {
		if with, err := out.With(text); err == nil {
			out = with
		}
	}
	return out
}

func (l List) With(text string) (List, error) { return l.put(len(l), text) }

func (l List) Changed(i int, text string) (List, error) { return l.put(i, text) }

func (l List) put(at int, text string) (List, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return nil, errors.New("a memory needs some text")
	}
	if i := slices.Index(l, text); i >= 0 && i != at {
		return nil, fmt.Errorf("already remembered: %q", text)
	}
	out := slices.Clone(l)
	if at == len(l) {
		return append(out, text), nil
	}
	out[at] = text
	return out, nil
}

func (l List) Without(i int) List { return slices.Delete(slices.Clone(l), i, i+1) }

func (l List) Compacted(from, to []string) List {
	var out List
	for _, text := range to {
		if !slices.Contains(from, text) || slices.Contains(l, text) {
			out = append(out, text)
		}
	}
	for _, text := range l {
		if !slices.Contains(from, text) {
			out = append(out, text)
		}
	}
	return Cleaned(out)
}

func (l List) Size() int {
	size := 0
	for _, text := range l {
		size += utf8.RuneCountInString(text)
	}
	return size
}

func (l List) For(hook string) []Memory {
	out := make([]Memory, len(l))
	for i, text := range l {
		out[i] = Of(hook, text)
	}
	return out
}

func (l List) Render() string {
	if len(l) == 0 {
		return ""
	}
	return "Things I've asked you to remember:\n- " + strings.Join(l, "\n- ") + "\n"
}
