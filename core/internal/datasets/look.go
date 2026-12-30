package datasets

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

const (
	writing    = ".writing-"
	converting = ".converting-"
	setAside   = "set-aside"

	EarlierKept  = 30 * 24 * time.Hour
	leftoverKept = 2 * time.Hour
	stillWritten = time.Minute
)

type Look struct {
	By     Definition
	At     time.Time
	Moves  []Move
	Unfit  int
	Why    string
	Unsure bool
	fit    []uint64
}

type Move struct {
	Found
	Aside bool
}

type Found struct {
	Path       string
	Size       int64
	ModifiedAt time.Time
}

func (l *Look) Same(as *Look) bool {
	if l == nil || as == nil {
		return l == as
	}
	return l.Unsure == as.Unsure && l.Unfit == as.Unfit && l.Why == as.Why && l.By.Source() == as.By.Source() && reflect.DeepEqual(l.Moves, as.Moves)
}

func (l *Look) AllFits(by Definition) bool {
	return l != nil && l.By.SameRules(by) && l.Unfit == 0 && !l.Unsure
}

func (l *Look) IsDue(by Definition, every time.Duration) bool {
	return l == nil || l.By.Source() != by.Source() || len(l.Moves) > 0 || l.Unfit > 0 || l.Unsure || time.Since(l.At) >= every
}

func found(file string, info fs.FileInfo) Found {
	return Found{file, info.Size(), info.ModTime()}
}

func (f Found) mark() uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(f.Path))
	_, _ = h.Write(binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint64([]byte{0}, uint64(f.Size)), uint64(f.ModifiedAt.UnixNano())))
	return h.Sum64()
}

type looking struct {
	*Look
	in      Folder
	holds   int
	rules   rules
	written *rules
	known   []uint64
	earlier map[int]*earlierVersion
	unread  error
}

type earlierVersion struct {
	rules     *Definition
	converted map[uint64]bool
	over      bool
	empty     bool
	about     []Found
}

func (f Folder) LookThrough(ctx context.Context, held Held, by Definition, last *Look) (*Look, error) {
	l := &looking{Look: &Look{By: by, At: time.Now()}, in: f, holds: held.Version, rules: by.rules(), earlier: map[int]*earlierVersion{}}
	if held.Rules != nil {
		written := held.Rules.rules()
		l.written = &written
	}
	if last != nil && last.By.SameRules(by) {
		l.known = last.fit
	}
	if err := cmp.Or(l.findsEarlierVersions(), f.eachIn(ctx, "", l.visits), l.findsLeftovers(ctx)); err != nil {
		return last, err
	}
	for _, v := range l.earlier {
		if v.empty && (v.converted == nil || v.over) {
			for _, is := range v.about {
				l.deletes(is)
			}
		}
	}
	slices.Sort(l.fit)
	return l.Look, l.unread
}

func (l *looking) deletes(is Found)   { l.Moves = append(l.Moves, Move{Found: is}) }
func (l *looking) setsAside(is Found) { l.Moves = append(l.Moves, Move{is, true}) }

func (l *looking) isOver(k Kind, is Found) bool {
	return k.Keep > 0 && l.At.Sub(is.ModifiedAt) >= k.Keep
}

func (l *looking) findsEarlierVersions() error {
	all, err := l.in.versions()
	if err != nil {
		return err
	}
	for _, v := range all {
		if v >= l.holds {
			continue
		}
		was := &earlierVersion{empty: true}
		if was.rules, err = l.in.rulesOf(v); err != nil {
			return err
		}
		at, err := l.in.convertedAt(v)
		if err != nil {
			return err
		}
		was.over = !at.IsZero() && l.At.Sub(at) >= EarlierKept
		if was.converted, err = l.in.convertedFrom(v); err != nil {
			return err
		}
		l.earlier[v] = was
	}
	return nil
}

func (f Folder) convertedFrom(version int) (map[uint64]bool, error) {
	raw, err := os.ReadFile(filepath.Join(f.of(version), converted))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []Found
	if err := json.Unmarshal(raw, &files); err != nil {
		return nil, nil
	}
	were := map[uint64]bool{}
	for _, is := range files {
		were[is.mark()] = true
	}
	return were, nil
}

func (l *looking) visits(is Found, _ string, e fs.DirEntry) error {
	top, rest, _ := strings.Cut(is.Path, "/")
	v := versionOf(top)
	was, file, isItsFile := l.earlier[v], "", false
	if v == l.holds || was != nil {
		file, isItsFile = strings.CutPrefix(rest, itsFiles+"/")
	}
	switch {
	case top == setAside:
		l.visitsSetAside(is, rest)
	case isItsFile && was == nil:
		l.visitsHeld(is, file, e)
	case isItsFile:
		l.visitsEarlier(is, file, was)
	case v == l.holds && (rest == File || rest == converted):
	case was != nil && (rest == File || rest == converted):
		was.about = append(was.about, is)
	default:
		l.setsAside(is)
	}
	return nil
}

func (l *looking) visitsHeld(is Found, file string, e fs.DirEntry) {
	mark := is.mark()
	_, known := slices.BinarySearch(l.known, mark)
	why := ""
	if !known {
		var err error
		if why, err = l.in.whyUnfit(l.rules, is, file, e); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				l.Unsure, l.unread = true, err
			}
			return
		}
	}
	if why == "" {
		if k, _ := l.By.kindOfFile(file); l.isOver(k, is) {
			l.deletes(is)
		}
		l.fit = append(l.fit, mark)
		return
	}
	if age := l.At.Sub(is.ModifiedAt); age >= 0 && age < stillWritten {
		l.Unsure = true
		return
	}
	switch fitted, err := l.fitsWhatItWasWrittenBy(is, file, e); {
	case err != nil:
		l.Unsure = true
	case fitted:
		if l.Unfit++; l.Unfit == 1 {
			l.Why = why
		}
	default:
		l.Unsure = true
		k, _ := l.written.of.kindOfFile(file)
		l.strays(k, is)
	}
}

func (l *looking) fitsWhatItWasWrittenBy(is Found, file string, e fs.DirEntry) (bool, error) {
	switch {
	case l.written == nil:
		return true, nil
	case l.written.of.SameRules(l.By):
		return false, nil
	}
	why, err := l.in.whyUnfit(*l.written, is, file, e)
	return why == "", err
}

func (l *looking) strays(k Kind, is Found) {
	if l.isOver(k, is) {
		l.deletes(is)
		return
	}
	l.setsAside(is)
}

func (l *looking) visitsEarlier(is Found, file string, was *earlierVersion) {
	was.empty = false
	var k Kind
	if was.rules != nil {
		k, _ = was.rules.kindOfFile(file)
	}
	switch wasConverted := was.converted[is.mark()]; {
	case !wasConverted:
		l.strays(k, is)
	case was.over || l.isOver(k, is):
		l.deletes(is)
	}
}

func (l *looking) visitsSetAside(is Found, from string) {
	version, file := asideFrom(from)
	by := &l.By
	if version != by.Version {
		by = nil
		if was := l.earlier[version]; was != nil {
			by = was.rules
		}
	}
	if by == nil {
		return
	}
	if k, _ := by.kindOfFile(file); l.isOver(k, is) {
		l.deletes(is)
	}
}

func (l *looking) findsLeftovers(ctx context.Context) error {
	tops, err := os.ReadDir(string(l.in))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range tops {
		if !strings.HasPrefix(e.Name(), converting) && !strings.HasPrefix(e.Name(), writing) {
			continue
		}
		info, err := e.Info()
		switch {
		case errors.Is(err, fs.ErrNotExist) || err == nil && l.At.Sub(info.ModTime()) < leftoverKept:
		case err != nil:
			return err
		case !e.IsDir():
			l.deletes(found(e.Name(), info))
		default:
			if err := l.in.eachIn(ctx, e.Name(), func(is Found, _ string, _ fs.DirEntry) error { l.deletes(is); return nil }); err != nil {
				return err
			}
		}
	}
	return nil
}

func notAFile(file string) string { return file + " isn't a file, but a link or something else" }

func (f Folder) whyUnfit(by rules, is Found, file string, e fs.DirEntry) (why string, err error) {
	if !e.Type().IsRegular() {
		return notAFile(file), nil
	}
	if _, stranger := by.of.kindOfFile(file); stranger != nil {
		return stranger.Error(), nil
	}
	if err := CheckSize(is.Size); err != nil {
		return file + " " + err.Error(), nil
	}
	content, err := os.ReadFile(f.at(is.Path))
	if err != nil {
		return "", err
	}
	if _, err := by.fits(file, content); err != nil {
		return err.Error(), nil
	}
	return "", nil
}

func (f Folder) at(file string) string { return filepath.Join(string(f), filepath.FromSlash(file)) }

func (f Folder) eachIn(ctx context.Context, dir string, visit func(is Found, file string, e fs.DirEntry) error) error {
	top := f.at(dir)
	if linked, err := filepath.EvalSymlinks(string(f)); err == nil {
		top = Folder(linked).at(dir)
	}
	return filepath.WalkDir(top, unlessGone(func(at string, e fs.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		if at != top && strings.HasPrefix(e.Name(), ".") {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		file, err := filepath.Rel(top, at)
		if err != nil {
			return err
		}
		file = filepath.ToSlash(file)
		return visit(found(path.Join(dir, file), info), file, e)
	}))
}
