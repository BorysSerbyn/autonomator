package notifier

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

const DefaultKeep = 30 * 24 * time.Hour

type Folder struct {
	dir  string
	keep time.Duration
}

func Open(dir string, keep time.Duration) *Folder { return &Folder{dir: dir, keep: keep} }

func DefaultDir() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, Command), err
}

var ErrUnknown = errors.New("no such notice")

type Filter struct {
	Pending bool     `json:"pending,omitempty" jsonschema:"only those no display has shown and nobody answered, oldest first"`
	IDs     []string `json:"ids,omitempty" jsonschema:"only these"`
	Tag     string   `json:"tag,omitempty" jsonschema:"only those with this tag"`
	Since   uint64   `json:"since,omitempty" jsonschema:"only those changed after this marker"`
	Limit   int      `json:"limit,omitempty" jsonschema:"at most this many, the first in the order listed (0: all)"`
}

func (f *Folder) Send(m Message) (Notice, error) {
	now := time.Now()
	n, err := m.prepared(now)
	if err == nil && !n.kept(now.Add(-f.keep)) {
		err = fmt.Errorf("a notice from %s is older than what's kept (%s)", n.At.Format(time.RFC3339), f.keep)
	}
	if err != nil {
		return Notice{}, err
	}
	sent := n
	err = f.changing(func(next uint64) ([]Notice, error) {
		if n.ID == "" {
			n.ID = newID(n.At)
		} else if had, err := f.read(n.ID); !errors.Is(err, ErrUnknown) {
			sent = had
			return nil, err
		}
		n.Changed = next
		sent = n
		return []Notice{n}, nil
	})
	return sent, err
}

func (f *Folder) Delivered(ids []string) ([]Notice, error) {
	var out []Notice
	err := f.changing(func(next uint64) ([]Notice, error) {
		now := time.Now()
		var changed []Notice
		var unknown []error
		for _, id := range ids {
			n, err := f.read(id)
			switch {
			case err != nil:
				unknown = append(unknown, err)
				continue
			case n.Delivered == nil:
				n.Delivered, n.Changed = &now, next
				changed = append(changed, n)
			}
			out = append(out, n)
		}
		return changed, errors.Join(unknown...)
	})
	return out, err
}

func (f *Folder) Chose(id, button string) (Notice, error) {
	var out Notice
	err := f.changing(func(next uint64) ([]Notice, error) {
		n, err := f.read(id)
		if err != nil {
			return nil, err
		}
		out = n
		chosen := &n.Clicked
		if button != "" {
			i := slices.IndexFunc(n.Buttons, func(b Button) bool { return b.Label == button })
			if i < 0 {
				return nil, fmt.Errorf("notice %s has no button %q", id, button)
			}
			chosen = &n.Buttons[i].Chosen
		}
		if *chosen != nil {
			return nil, nil
		}
		now := time.Now()
		*chosen, n.Changed = &now, next
		out = n
		return []Notice{n}, nil
	})
	return out, err
}

func (f *Folder) List(filter Filter) ([]Notice, error) {
	all, _, err := f.all()
	if err != nil {
		return nil, err
	}
	list := slices.DeleteFunc(all, func(n Notice) bool {
		return filter.Pending && !n.Pending() || len(filter.IDs) > 0 && !slices.Contains(filter.IDs, n.ID) ||
			filter.Tag != "" && !slices.Contains(n.Tags, filter.Tag) || n.Changed <= filter.Since
	})
	slices.SortStableFunc(list, func(a, b Notice) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	if !filter.Pending {
		slices.Reverse(list)
	}
	if filter.Limit > 0 && len(list) > filter.Limit {
		list = list[:filter.Limit]
	}
	return list, nil
}

func (f *Folder) Changed() (uint64, error) {
	raw, err := os.ReadFile(f.marker())
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
}

func (f *Folder) changing(edit func(next uint64) ([]Notice, error)) error {
	unlock, err := filelock.Lock(filepath.Join(f.dir, "lock"), true)
	if err != nil {
		return err
	}
	defer unlock()
	was, err := f.Changed()
	if err != nil {
		return fmt.Errorf("the marker of the last change can't be read: %w", err)
	}
	changed, editErr := edit(was + 1)
	if len(changed) == 0 {
		return editErr
	}
	if err := atomicfile.Write(f.marker(), []byte(strconv.FormatUint(was+1, 10))); err != nil {
		return err
	}
	for _, n := range changed {
		raw, err := json.Marshal(n)
		if err == nil {
			err = atomicfile.Write(f.path(n.ID), raw)
		}
		if err != nil {
			return err
		}
	}
	return errors.Join(editErr, f.forgetOld())
}

func (f *Folder) forgetOld() error {
	all, _, err := f.all()
	oldest := time.Now().Add(-f.keep)
	var errs []error
	for _, n := range all {
		if !n.kept(oldest) {
			errs = append(errs, os.Remove(f.path(n.ID)))
		}
	}
	return errors.Join(append(errs, err)...)
}

func (f *Folder) all() (notices []Notice, unreadable []string, err error) {
	entries, err := os.ReadDir(f.notices())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || strings.HasPrefix(id, ".") {
			continue
		}
		n, readErr := f.read(id)
		if readErr != nil {
			unreadable = append(unreadable, e.Name())
			continue
		}
		notices = append(notices, n)
	}
	return notices, unreadable, err
}

func (f *Folder) read(id string) (Notice, error) {
	if !idPattern.MatchString(id) {
		return Notice{}, fmt.Errorf("%w: %q", ErrUnknown, id)
	}
	raw, err := os.ReadFile(f.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return Notice{}, fmt.Errorf("%w: %s", ErrUnknown, id)
	}
	if err != nil {
		return Notice{}, err
	}
	var n Notice
	if err := json.Unmarshal(raw, &n); err != nil || n.ID != id {
		return Notice{}, fmt.Errorf("notice %s can't be read: %w", id, cmpErr(err, "its ID isn't its file's name"))
	}
	return n, nil
}

func cmpErr(err error, otherwise string) error {
	if err != nil {
		return err
	}
	return errors.New(otherwise)
}

func (f *Folder) notices() string       { return filepath.Join(f.dir, "notices") }
func (f *Folder) path(id string) string { return filepath.Join(f.notices(), id+".json") }
func (f *Folder) marker() string        { return filepath.Join(f.dir, "changed") }

func newID(at time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return at.UTC().Format("20060102T150405.000000000") + "-" + hex.EncodeToString(b)
}
