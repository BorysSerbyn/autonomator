package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
)

func statusLineCarriesMine(a *App, _ secrets.Store) error {
	return leftAsIs(a.Layout.statusLineCarriesMine())
}

func (l Layout) formerStatusLinePath() string { return l.in("statusline.json") }

func (l Layout) formerlyWrapped() (is struct {
	StatusLine json.RawMessage `json:"statusLine"`
}, err error) {
	b, err := os.ReadFile(l.formerStatusLinePath())
	if err != nil {
		return is, err
	}
	return is, json.Unmarshal(b, &is)
}

func (l Layout) statusLineCarriesMine() error {
	was, err := l.formerlyWrapped()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, f := range claudecode.ClaudeStatusLineFormats() {
		if carries, err := statusline.Carry(f, was.StatusLine); err != nil {
			return err
		} else if carries {
			return l.forgetFormerStatusLine()
		}
	}
	return nil
}

func (l Layout) forgetFormerStatusLine() error {
	if err := os.Remove(l.formerStatusLinePath()); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (l Layout) formerStatusLine(f statusline.Format) string {
	was, err := l.formerlyWrapped()
	if err != nil {
		return ""
	}
	return f.MyCommand(was.StatusLine)
}
