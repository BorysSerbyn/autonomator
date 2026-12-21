package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const (
	formerNotifyServer = "notify"
	formerNotifyTool   = formerNotifyServer + "/" + NotifyTool
)

var (
	formerNotify      = `["']?` + formerNotifyServer + `["']?`
	formerNotifyAlone = regexp.MustCompile(`\[\s*` + formerNotify + `\s*\]`)
	formerNotifyFirst = regexp.MustCompile(`\[\s*` + formerNotify + `\s*,\s*`)
	formerNotifyAfter = regexp.MustCompile(`\s*,\s*` + formerNotify + `(\s*[,\]])`)
	formerNotifyItem  = regexp.MustCompile(`(?m)^[ \t]*-[ \t]*` + formerNotify + `[ \t]*(#.*)?(\n|$)`)
)

func notifyTheAppsOwn(a *App, _ secrets.Store) error {
	paths, _ := filepath.Glob(filepath.Join(a.Layout.Automations(), "prompts", "*"+prompts.Ext))
	rewrites := map[string][]byte{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if to := withoutNotifyServer(string(raw)); to != string(raw) {
			rewrites[path] = []byte(to)
		}
	}
	state, _ := os.ReadFile(a.Layout.State())
	if len(rewrites) == 0 && !bytes.Contains(state, []byte(`"`+formerNotifyServer+`"`)) && !bytes.Contains(state, []byte(`"`+formerNotifyTool+`"`)) {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the prompts that name the notify server: %w", err))
	}
	failed := map[string]bool{}
	written := a.keepingUnedited(func() error {
		var errs []error
		for _, path := range slices.Sorted(maps.Keys(rewrites)) {
			if err := atomicfile.Write(path, rewrites[path]); err != nil {
				failed[automationKey+strings.TrimSuffix(filepath.Base(path), prompts.Ext)] = true
				errs = append(errs, leftAsIs(fmt.Errorf("%s, which names the notify server: %w", path, err)))
			}
		}
		return errors.Join(errs...)
	})
	g.mu.Lock()
	keys := slices.Sorted(maps.Keys(g.saved))
	g.mu.Unlock()
	errs := []error{written}
	for _, key := range keys {
		if strings.HasPrefix(key, automationKey) && !failed[key] {
			if err := g.edit(key, withoutNotifyTrusted); err != nil {
				errs = append(errs, leftAsIs(fmt.Errorf("the trust of %s: %w", strings.TrimPrefix(key, automationKey), err)))
			}
		}
	}
	return errors.Join(append(errs, g.loop.apply(&filesChanged{All: true}, &holding{}), g.save())...)
}

func withoutNotifyServer(src string) string {
	end := strings.Index(src, "\n---")
	if !strings.HasPrefix(src, "---") || end < 0 {
		return src
	}
	head := editKey(src[:end], prompts.Namespace+".servers", func(v string) string {
		v = formerNotifyAlone.ReplaceAllString(v, "[]")
		v = formerNotifyFirst.ReplaceAllString(v, "[")
		v = formerNotifyAfter.ReplaceAllString(v, "$1")
		return formerNotifyItem.ReplaceAllString(v, "")
	})
	return strings.ReplaceAll(head, formerNotifyTool, NotifyTool) + src[end:]
}

func withoutNotifyTrusted(raw json.RawMessage) (json.RawMessage, error) {
	if !bytes.Contains(raw, []byte(`"`+formerNotifyServer+`"`)) && !bytes.Contains(raw, []byte(`"`+formerNotifyTool+`"`)) {
		return raw, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v map[string]any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	surface, ok := field(field(v, "trust"), "surface").(map[string]any)
	if !ok {
		return raw, nil
	}
	var servers, tools []any
	for _, s := range items(surface["servers"]) {
		if s != formerNotifyServer {
			servers = append(servers, s)
		}
	}
	for _, t := range items(surface["tools"]) {
		if t == formerNotifyTool {
			t = NotifyTool
		}
		if !slices.Contains(tools, t) {
			tools = append(tools, t)
		}
	}
	surface["servers"], surface["tools"] = orEmpty(servers), orEmpty(tools)
	return json.Marshal(v)
}

func orEmpty(l []any) []any {
	if l == nil {
		return []any{}
	}
	return l
}
