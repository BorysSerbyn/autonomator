package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/names"
)

const (
	LLMProvidersField = "llmProviders"
	Providers         = "providers"
)

func OfProvider(name, field string) string { return Providers + "." + name + "." + field }

type LLMProvider struct{ Name, Model, Effort string }

type LLMProviders []LLMProvider

func (p LLMProvider) options() map[string]string {
	given := map[string]string{"model": p.Model, "effort": p.Effort}
	maps.DeleteFunc(given, func(_, value string) bool { return value == "" })
	return given
}

func (p *LLMProvider) set(option, value string) error {
	switch option {
	case "model":
		p.Model = value
	case "effort":
		p.Effort = value
	default:
		return fmt.Errorf("%s has no %q: a provider on the list takes a model and an effort", p.Name, option)
	}
	if value == "" || strings.ContainsAny(value, ", \t\n") {
		return fmt.Errorf("%s: %q can't be its %s", p.Name, value, option)
	}
	return nil
}

func (p LLMProvider) String() string {
	text, given := p.Name, p.options()
	for _, option := range []string{"model", "effort"} {
		if value, is := given[option]; is {
			text += " " + option + "=" + value
		}
	}
	return text
}

func (p LLMProvider) MarshalJSON() ([]byte, error) {
	if given := p.options(); len(given) > 0 {
		return json.Marshal(map[string]any{p.Name: given})
	}
	return json.Marshal(p.Name)
}

func (l LLMProviders) String() string {
	each := make([]string, len(l))
	for i, p := range l {
		each[i] = p.String()
	}
	return strings.Join(each, ", ")
}

func (l LLMProviders) Named(name string) (is LLMProvider, listed bool) {
	if i := slices.IndexFunc(l, func(p LLMProvider) bool { return p.Name == name }); i >= 0 {
		return l[i], true
	}
	return is, false
}

func LLMProvidersIn(text string) (LLMProviders, error) {
	var list LLMProviders
	for one := range strings.SplitSeq(text, ",") {
		words := strings.Fields(one)
		if len(words) == 0 {
			return nil, errors.New("want providers, separated by commas, each with a model and an effort if it needs them: claude-code model=opus effort=high, codex")
		}
		p := LLMProvider{Name: words[0]}
		for _, word := range words[1:] {
			option, value, _ := strings.Cut(word, "=")
			if err := p.set(option, value); err != nil {
				return nil, err
			}
		}
		list = append(list, p)
	}
	return list, list.check()
}

func LLMProvidersOf(written []any) (LLMProviders, error) {
	list := LLMProviders{}
	for _, item := range written {
		p := LLMProvider{}
		switch item := item.(type) {
		case string:
			p.Name = item
		case map[string]any:
			if len(item) != 1 {
				return nil, errors.New("each provider is an item of its own: its name, or its name with a model and an effort ({claude-code: {model: opus, effort: high}})")
			}
			for name, options := range item {
				p.Name = name
				given, ok := options.(map[string]any)
				if !ok && options != nil {
					return nil, fmt.Errorf("%s: want its model and effort ({model: opus, effort: high}), got %v", name, options)
				}
				for _, option := range slices.Sorted(maps.Keys(given)) {
					if err := p.set(option, fmt.Sprint(given[option])); err != nil {
						return nil, err
					}
				}
			}
		default:
			return nil, fmt.Errorf("%v isn't a provider's name", item)
		}
		list = append(list, p)
	}
	return list, list.check()
}

func (l LLMProviders) check() error {
	if len(l) == 0 {
		return errors.New("list at least one provider")
	}
	seen := map[string]bool{}
	for _, p := range l {
		switch {
		case p.Name == ModelAPI || !names.Valid(p.Name):
			return fmt.Errorf("%q isn't a provider's name", p.Name)
		case seen[p.Name]:
			return fmt.Errorf("%s is listed twice", p.Name)
		}
		seen[p.Name] = true
	}
	return nil
}

type LLMProviderChange struct {
	Provider      string
	Model, Effort *string
	By            int
	Remove        bool
}

func (l LLMProviders) Changed(c LLMProviderChange) (LLMProviders, error) {
	list := slices.Clone(l)
	at := slices.IndexFunc(list, func(p LLMProvider) bool { return p.Name == c.Provider })
	switch {
	case at < 0 && (c.Remove || c.By != 0):
		return nil, fmt.Errorf("%s isn't on its list", c.Provider)
	case c.Remove:
		list = slices.Delete(list, at, at+1)
		return list, list.check()
	case at < 0:
		list, at = append(list, LLMProvider{Name: c.Provider}), len(list)
	}
	is := list[at]
	for option, value := range map[string]*string{"model": c.Model, "effort": c.Effort} {
		if value == nil {
			continue
		}
		if err := is.set(option, *value); err != nil && *value != "" {
			return nil, err
		}
	}
	to := min(max(at+c.By, 0), len(list)-1)
	list = slices.Insert(slices.Delete(list, at, at+1), to, is)
	return list, list.check()
}
