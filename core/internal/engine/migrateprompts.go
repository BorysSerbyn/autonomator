package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

var (
	formerNamespace = regexp.MustCompile(`(?m)^automator\.`)
	formerOnStream  = regexp.MustCompile(`(?m)^(` + routines.Namespace + `\.on\.)` + formerStream + `:`)
	formerModel     = regexp.MustCompile(`^(\s*["']?)(?:` + formerLocal + `|openai-compat)/`)
	formerBackends  = regexp.MustCompile(`\b(?:` + formerBackend + `|` + formerLocal + `)\b`)
	formerEventKey  = regexp.MustCompile(`(\{\{[^}]*?)\b` + formerStream + `\b`)
)

func migratePrompts(a *App, _ secrets.Store) error {
	paths, _ := filepath.Glob(filepath.Join(a.Layout.Routines(), "*"+routines.Ext))
	hookPaths, _ := filepath.Glob(filepath.Join(a.Layout.Hooks(), "*", hooks.PromptFile))
	rewrites := map[string]string{}
	for _, path := range append(paths, hookPaths...) {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if to := currentPrompt(string(raw), filepath.Base(path) == hooks.PromptFile); to != string(raw) {
			rewrites[path] = to
		}
	}
	if len(rewrites) == 0 {
		return nil
	}
	return a.keepingUnedited(func() error {
		for path, to := range rewrites {
			if err := atomicfile.Write(path, []byte(to)); err != nil {
				return err
			}
		}
		return nil
	})
}

func currentPrompt(src string, hook bool) string {
	end := strings.Index(src, "\n---")
	if !strings.HasPrefix(src, "---") || end < 0 {
		return src
	}
	head := formerNamespace.ReplaceAllString(src[:end], routines.Namespace+".")
	head = formerOnStream.ReplaceAllString(head, "${1}stream:")
	head = editKey(head, routines.Namespace+".on", streamNamed)
	head = editKey(head, "model", func(v string) string { return formerModel.ReplaceAllString(v, "${1}openai/") })
	head = editKey(head, routines.Namespace+".backends", func(v string) string { return formerBackends.ReplaceAllString(v, "api") })
	body := src[end:]
	if hook {
		body = formerEventKey.ReplaceAllString(body, "${1}stream")
	}
	return head + body
}
