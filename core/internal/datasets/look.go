package datasets

import (
	"context"
	"encoding/binary"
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
	copies     = "copies"

	CopyKept     = 30 * 24 * time.Hour
	leftoverKept = 2 * time.Hour
	stillWritten = time.Minute
	AtOnce       = 500
)

type Look struct {
	By      Definition
	At      time.Time
	Overdue []Found
	Unfit   []Unfit
	Others  []int
	Unsure  bool
	fit     []uint64
}

type Found struct {
	Path       string
	Size       int64
	ModifiedAt time.Time
}

type Unfit struct {
	Found
	Why  string
	Over bool
}

func (l *Look) Same(as *Look) bool {
	if l == nil || as == nil {
		return l == as
	}
	return l.Unsure == as.Unsure && l.By.Source() == as.By.Source() && reflect.DeepEqual(l.Overdue, as.Overdue) && reflect.DeepEqual(l.Unfit, as.Unfit) && slices.Equal(l.Others, as.Others)
}

func (l *Look) AllFits(by Definition) bool {
	return l != nil && l.By.SameRules(by) && len(l.Unfit) == 0 && !l.Unsure
}

func (l *Look) IsDue(by Definition, every time.Duration) bool {
	return l == nil || l.By.Source() != by.Source() || len(l.Overdue) > 0 || len(l.Unfit) > 0 || len(l.Others) > 0 || l.Unsure || time.Since(l.At) >= every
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

var errEnough = errors.New("enough was found for one look")

func (f Folder) LookThrough(ctx context.Context, by Definition, last *Look) (*Look, error) {
	l := &Look{By: by, At: time.Now()}
	var known []uint64
	if last != nil && last.By.SameRules(by) {
		known = last.fit
	}
	unread, err := f.looksForUnfit(ctx, l, known)
	if errors.Is(err, errEnough) {
		l.fit, err = append(l.fit, known...), nil
	}
	if err == nil {
		err = errors.Join(f.looksForLeftovers(ctx, l), f.looksThroughCopies(ctx, l), f.looksThroughSetAside(ctx, l))
	}
	if err != nil {
		return last, err
	}
	slices.Sort(l.fit)
	l.fit = slices.Compact(l.fit)
	return l, unread
}

func (l *Look) overdue(file Found) {
	if len(l.Overdue) < AtOnce {
		l.Overdue = append(l.Overdue, file)
	}
}

func (l *Look) isOver(kept time.Duration, file Found) bool {
	return kept > 0 && l.At.Sub(file.ModifiedAt) >= kept
}

func (l *Look) overdueBy(kept time.Duration, file Found) {
	if l.isOver(kept, file) {
		l.overdue(file)
	}
}

func (l *Look) doesntFit(file Found, kept time.Duration, why string) error {
	if age := l.At.Sub(file.ModifiedAt); age >= 0 && age < stillWritten {
		l.Unsure = true
		return nil
	}
	if l.Unfit = append(l.Unfit, Unfit{file, why, l.isOver(kept, file)}); len(l.Unfit) >= AtOnce {
		return errEnough
	}
	return nil
}

func (f Folder) looksForUnfit(ctx context.Context, l *Look, known []uint64) (unread, err error) {
	holding, err := f.versions()
	if err != nil {
		return nil, err
	}
	l.Others = slices.DeleteFunc(holding, func(v int) bool { return v == l.By.Version })
	rules := l.By.rules()
	err = f.eachIn(ctx, versionFolder(l.By.Version), func(is Found, file string, e fs.DirEntry) error {
		k, why := l.By.kindOfFile(file)
		switch mark := is.mark(); {
		case !e.Type().IsRegular():
			return l.doesntFit(is, k.Keep, notAFile(file))
		case why != nil:
			return l.doesntFit(is, k.Keep, why.Error())
		default:
			if _, fits := slices.BinarySearch(known, mark); !fits {
				why, err := f.whyUnfit(rules, is, file)
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					l.Unsure, unread = true, err
				}
				if err != nil {
					return nil
				}
				if why != "" {
					return l.doesntFit(is, k.Keep, why)
				}
			}
			l.fit = append(l.fit, mark)
			l.overdueBy(k.Keep, is)
			return nil
		}
	})
	return unread, err
}

func notAFile(file string) string { return file + " isn't a file, but a link or something else" }

func (f Folder) whyUnfit(by rules, is Found, file string) (why string, err error) {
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

func (f Folder) looksForLeftovers(ctx context.Context, l *Look) error {
	tops, err := os.ReadDir(string(f))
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
			l.overdue(found(e.Name(), info))
		default:
			if err := f.eachIn(ctx, e.Name(), func(is Found, _ string, _ fs.DirEntry) error { l.overdue(is); return nil }); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f Folder) looksThroughCopies(ctx context.Context, l *Look) error {
	made, err := os.ReadDir(f.at(copies))
	if errors.Is(err, fs.ErrNotExist) || len(l.Others) > 0 {
		return nil
	}
	for _, e := range made {
		madeAt, isOne := copyMadeAt(e.Name())
		if !isOne || !e.IsDir() {
			continue
		}
		in, over := path.Join(copies, e.Name()), l.At.Sub(madeAt) >= CopyKept
		by := f.rulesOfCopy(in, l.By.Name())
		if err := f.eachIn(ctx, in, func(is Found, file string, _ fs.DirEntry) error {
			if over {
				l.overdue(is)
			} else if file, isOne := strings.CutPrefix(file, copiedFiles+"/"); isOne {
				if k, stranger := by.kindOfFile(file); stranger == nil {
					l.overdueBy(k.Keep, is)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return err
}

func (f Folder) rulesOfCopy(in, name string) Definition {
	raw, _ := os.ReadFile(f.at(path.Join(in, File)))
	by, _ := Parse(name, File, string(raw))
	return by
}

func (f Folder) looksThroughSetAside(ctx context.Context, l *Look) error {
	known := map[int]Definition{l.By.Version: l.By}
	return f.eachIn(ctx, setAside, func(is Found, file string, _ fs.DirEntry) error {
		version, file := asideFrom(file)
		by, looked := known[version]
		if !looked {
			made, err := f.copiesOf(version)
			if err != nil {
				return err
			}
			if len(made) > 0 {
				by = f.rulesOfCopy(slices.Max(made), l.By.Name())
			}
			known[version] = by
		}
		if k, stranger := by.kindOfFile(file); stranger == nil {
			l.overdueBy(k.Keep, is)
		}
		return nil
	})
}
