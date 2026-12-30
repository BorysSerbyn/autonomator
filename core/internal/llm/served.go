package llm

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

type ServesModels interface {
	Served(ctx context.Context, named ...string) Served
}

type Served struct {
	Models               []ServedModel
	Listed               bool
	Unlisted             string
	Named                map[string]AskedByName
	Unreachable          bool
	NeedsKey, KeyRefused bool
	Problem              string
}

type ServedModel struct {
	ID       string
	Family   string
	Released time.Time
}

type AskedByName struct {
	ID    string
	Lacks bool
}

func (s Served) IDs() []string {
	ids := make([]string, 0, len(s.Models))
	for _, m := range s.Models {
		ids = append(ids, m.ID)
	}
	return ids
}

func (s Served) Families() []string {
	names := []string{}
	for _, m := range s.Models {
		if m.Family != "" && !slices.Contains(names, m.Family) {
			names = append(names, m.Family)
		}
	}
	return names
}

func (s Served) Names() []string { return append(s.Families(), s.IDs()...) }

func (s Served) Exactly(name string) (id string, err error) {
	if !s.Listed {
		return name, nil
	}
	if id, err = s.byItsList(name); err == nil {
		return id, nil
	}
	if is := s.Named[name]; !is.Lacks {
		return cmp.Or(is.ID, name), nil
	}
	return "", err
}

func (s Served) Has(name string) bool {
	_, err := s.byItsList(name)
	return s.Listed && err == nil || s.Named[name].ID != ""
}

func (s Served) Unasked(names []string) (unasked []string) {
	for _, name := range names {
		if _, asked := s.Named[name]; s.Listed && !asked && !s.Has(name) {
			unasked = append(unasked, name)
		}
	}
	return unasked
}

func (s Served) byItsList(name string) (id string, err error) {
	if ids := s.IDs(); slices.Contains(ids, name) || !strings.Contains(name, ":") && slices.Contains(ids, name+":latest") {
		return name, nil
	}
	saysFamilies, called := len(s.Families()) > 0, map[string][]ServedModel{}
	for _, m := range s.Models {
		family := m.Family
		if !saysFamilies {
			family = familyIn(m.ID)
		}
		if family != "" && (family == name || !saysFamilies && slices.Contains(shorterNames(family), name)) {
			called[family] = append(called[family], m)
		}
	}
	if len(called) == 0 {
		return "", fmt.Errorf("doesn't have the model %s", name)
	}
	if len(called) > 1 {
		return "", fmt.Errorf("has more than one kind of model called %s: %s", name, strings.Join(slices.Sorted(maps.Keys(called)), ", "))
	}
	for _, all := range called {
		slices.SortFunc(all, func(a, b ServedModel) int {
			return cmp.Or(b.Released.Compare(a.Released), cmp.Compare(len(a.ID), len(b.ID)), cmp.Compare(a.ID, b.ID))
		})
		if len(all) > 1 && all[0].Released.Unix() <= 0 {
			return "", fmt.Errorf("doesn't say which of its %s models is the newest", name)
		}
		id = all[0].ID
	}
	return id, nil
}

func familyIn(id string) string {
	if strings.Contains(id, ":") {
		return ""
	}
	from := strings.LastIndex(id, "/") + 1
	words := slices.DeleteFunc(strings.Split(id[from:], "-"), func(w string) bool { return strings.ContainsAny(w, "0123456789") })
	if len(words) == 0 {
		return ""
	}
	return id[:from] + strings.Join(words, "-")
}

func shorterNames(family string) []string {
	bare := family[strings.LastIndex(family, "/")+1:]
	return []string{bare, bare[strings.LastIndex(bare, "-")+1:]}
}
