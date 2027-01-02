package archive

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type Entry[E any] interface {
	Filed() (id string, at time.Time)
	FiledAs(id string) E
}

type Keep[E any] struct {
	Newest int
	Within time.Duration
	While  func(E) bool
	Until  func(E) bool
	BackTo func(E) bool
	As     func(E) E
	OnDisk bool
}

type Archive[E Entry[E]] struct {
	dir     string
	keep    Keep[E]
	mu      sync.RWMutex
	kept    []inMemory[E]
	lost    []Filing
	letGo   time.Time
	says    []func()
	nowhere error
}

type ReadOnly[E any] interface {
	Writable() error
	Named(e E, elsewhere func(id string) bool) E
	Kept() []E
	Newest(passes func(E) bool) (E, bool)
	Back(to func() time.Time, do func(*E)) error
	Get(id string) (E, error)
	From(at time.Time) ([]E, error)
	Since(at time.Time, each func(*E)) error
	KeptSince(at time.Time, each func(*E))
	EachKept(do func(*E))
	Empty() bool
	Listed() ([]Filing, error)
}

type Filing struct {
	ID string
	At time.Time
}

func (f Filing) named() (at time.Time) {
	at, _ = Stamped(f.ID)
	return at
}

type inMemory[E any] struct {
	Filing
	is E
}

var ErrNone = errors.New("no such entry")

func Open[E Entry[E]](dir string, keep Keep[E]) (*Archive[E], error) {
	a := &Archive[E]{dir: dir, keep: keep}
	filed, err := a.Listed()
	errs := []error{err}
	now, reached := time.Now(), keep.BackTo == nil
	for i, f := range slices.Backward(filed) {
		recent := a.recent(len(filed)-1-i, f.At, now)
		if !recent && reached && keep.While == nil {
			a.letsGoOf(f.At)
			continue
		}
		e, err := a.read(f.ID)
		if err != nil {
			a.lost, errs = append(a.lost, f), append(errs, err)
			continue
		}
		reached = reached || keep.BackTo(e)
		if recent || a.passes(e) {
			a.kept = append(a.kept, a.held(e))
		} else {
			_, at := e.Filed()
			a.letsGoOf(at)
		}
	}
	slices.SortFunc(a.kept, inMemory[E].order)
	a.forget(now)
	return a, errors.Join(errs...)
}

func InMemory[E Entry[E]](keep Keep[E]) *Archive[E] { return &Archive[E]{keep: keep} }

func Nowhere[E Entry[E]](why error) *Archive[E] { return &Archive[E]{nowhere: why} }

func (a *Archive[E]) Writable() error { return a.nowhere }

func (a *Archive[E]) TriesToWrite() error {
	if a.nowhere != nil || a.dir == "" {
		return a.nowhere
	}
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return err
	}
	tried := filepath.Join(a.dir, ".tried")
	err := os.WriteFile(tried, make([]byte, aBlock), 0o600)
	_ = os.Remove(tried)
	return err
}

const aBlock = 4 << 10

func (a *Archive[E]) Tells(says func()) { a.says = append(a.says, says) }

func (a *Archive[E]) changed() {
	for _, says := range a.says {
		says()
	}
}

func (a *Archive[E]) held(e E) inMemory[E] {
	id, at := e.Filed()
	if a.keep.As != nil {
		e = a.keep.As(e)
	}
	return inMemory[E]{Filing{id, at}, e}
}

func (a *Archive[E]) Append(e E) (E, error) {
	defer a.changed()
	a.mu.Lock()
	defer a.mu.Unlock()
	e = a.named(e, nowhere)
	return e, a.file(e)
}

func (a *Archive[E]) Named(e E, elsewhere func(id string) bool) E {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.named(e, elsewhere)
}

func nowhere(string) bool { return false }

func (a *Archive[E]) named(e E, elsewhere func(id string) bool) E {
	free := func(id string) bool {
		taken, _ := a.has(id)
		return !taken && !elsewhere(id)
	}
	id, at := e.Filed()
	if id != "" && free(id) {
		return e
	}
	at = at.Truncate(time.Second)
	if newest := a.newestStamp(); newest.Truncate(time.Second).Equal(at) {
		at = newest.Add(1)
	}
	for !free(stamp(at)) {
		at = at.Add(1)
	}
	return e.FiledAs(stamp(at))
}

func (a *Archive[E]) newestStamp() (at time.Time) {
	if len(a.kept) > 0 {
		at = a.kept[len(a.kept)-1].named()
	}
	return at
}

func (a *Archive[E]) Refile(e E) error {
	defer a.changed()
	a.mu.Lock()
	defer a.mu.Unlock()
	id, _ := e.Filed()
	if _, err := Stamped(id); err != nil {
		return fmt.Errorf("%q doesn't read as a time", id)
	}
	if taken, err := a.has(id); taken || err != nil {
		return cmp.Or(err, fmt.Errorf("%s is filed already", id))
	}
	if err := a.file(e.FiledAs(id)); err != nil {
		a.unkeep(id)
		return err
	}
	return nil
}

func (a *Archive[E]) has(id string) (bool, error) {
	if a.index(id) >= 0 {
		return true, nil
	}
	if a.dir == "" {
		return false, nil
	}
	_, err := os.Stat(a.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (a *Archive[E]) Change(e E) error {
	defer a.changed()
	a.mu.Lock()
	defer a.mu.Unlock()
	id, _ := e.Filed()
	if has, err := a.has(id); !has {
		return cmp.Or(err, fmt.Errorf("%w: %s", ErrNone, id))
	}
	return a.file(e)
}

func (a *Archive[E]) file(e E) error {
	if a.nowhere != nil {
		return a.nowhere
	}
	var err error
	if a.dir != "" {
		if err = os.MkdirAll(a.dir, 0o700); err == nil {
			id, _ := e.Filed()
			err = atomicfile.WriteJSON(a.path(id), e)
		}
	}
	if err != nil && a.keep.OnDisk {
		return err
	}
	held := a.held(e)
	if i := a.index(held.ID); i >= 0 {
		a.kept = slices.Delete(a.kept, i, i+1)
	}
	i, _ := slices.BinarySearchFunc(a.kept, held, inMemory[E].order)
	a.kept = slices.Insert(a.kept, i, held)
	a.forget(time.Now())
	return err
}

func (a *Archive[E]) forget(now time.Time) {
	kept := a.kept[:0]
	for i, e := range a.kept {
		if a.recent(len(a.kept)-1-i, e.At, now) || a.passes(e.is) {
			kept = append(kept, e)
		} else {
			a.letsGoOf(e.At)
		}
	}
	clear(a.kept[len(kept):])
	a.kept = kept
}

func (a *Archive[E]) letsGoOf(at time.Time) {
	if at.After(a.letGo) {
		a.letGo = at
	}
}

func (a *Archive[E]) passes(e E) bool {
	return a.keep.While != nil && a.keep.While(e) || a.keep.Until != nil && !a.keep.Until(e)
}

func (a *Archive[E]) recent(newer int, at, now time.Time) bool {
	return newer < a.keep.Newest || a.keep.Within > 0 && now.Sub(at) < a.keep.Within
}

func (a *Archive[E]) Drop(ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	defer a.changed()
	a.mu.Lock()
	defer a.mu.Unlock()
	var errs []error
	for _, id := range ids {
		if a.dir != "" {
			if err := os.Remove(a.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
				if a.keep.OnDisk {
					continue
				}
			}
		}
		a.unkeep(id)
	}
	return errors.Join(errs...)
}

func (a *Archive[E]) unkeep(id string) {
	if i := a.index(id); i >= 0 {
		a.kept = slices.Delete(a.kept, i, i+1)
	}
	a.lost = slices.DeleteFunc(a.lost, func(f Filing) bool { return f.ID == id })
}

func (a *Archive[E]) DropAll() error {
	listed, err := a.Listed()
	ids := make([]string, len(listed))
	for i, f := range listed {
		ids[i] = f.ID
	}
	return errors.Join(err, a.Drop(ids...))
}

func (a *Archive[E]) Kept() []E {
	a.mu.RLock()
	defer a.mu.RUnlock()
	all := make([]E, len(a.kept))
	for i, e := range a.kept {
		all[i] = e.is
	}
	return all
}

func (a *Archive[E]) Newest(passes func(E) bool) (E, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, e := range slices.Backward(a.kept) {
		if passes(e.is) {
			return e.is, true
		}
	}
	var none E
	return none, false
}

func (a *Archive[E]) Back(to func() time.Time, do func(*E)) error {
	filed, err := a.Listed()
	errs := []error{err}
	for _, f := range slices.Backward(filed) {
		if f.At.Before(to().Truncate(time.Second)) {
			break
		}
		e, err := a.inMemoryOrOnDisk(f.ID)
		if err == nil {
			do(&e)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (a *Archive[E]) inMemoryOrOnDisk(id string) (E, error) {
	a.mu.RLock()
	i := a.index(id)
	if i >= 0 {
		defer a.mu.RUnlock()
		return a.kept[i].is, nil
	}
	a.mu.RUnlock()
	return a.Get(id)
}

func (a *Archive[E]) Get(id string) (E, error) {
	if a.dir != "" {
		return a.read(id)
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if i := a.index(id); i >= 0 {
		return a.kept[i].is, nil
	}
	var none E
	return none, fmt.Errorf("%w: %s", ErrNone, id)
}

func (a *Archive[E]) From(at time.Time) (out []E, err error) {
	err = a.eachOnDisk(at, func(e *E) {
		if _, when := (*e).Filed(); !when.Before(at) {
			out = append(out, *e)
		}
	})
	return out, err
}

func (a *Archive[E]) Since(at time.Time, each func(*E)) error {
	if a.keepsAllSince(at) {
		a.KeptSince(at, each)
		return nil
	}
	return a.eachOnDisk(at, each)
}

func (a *Archive[E]) eachOnDisk(at time.Time, each func(*E)) error {
	at = at.Truncate(time.Second)
	filed, err := a.Listed()
	errs := []error{err}
	for _, f := range filed {
		if f.At.Before(at) {
			continue
		}
		e, err := a.Get(f.ID)
		_, when := e.Filed()
		switch {
		case err == nil && !when.Before(at):
			each(&e)
		case err != nil && !errors.Is(err, ErrNone):
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (a *Archive[E]) keepsAllSince(at time.Time) bool {
	at = at.Truncate(time.Second)
	a.mu.RLock()
	defer a.mu.RUnlock()
	return time.Since(at) < a.keep.Within && a.letGo.Before(at) && !slices.ContainsFunc(a.lost, func(f Filing) bool { return !f.At.Before(at) })
}

func (a *Archive[E]) KeptSince(at time.Time, each func(*E)) {
	at = at.Truncate(time.Second)
	a.mu.RLock()
	defer a.mu.RUnlock()
	from, _ := slices.BinarySearchFunc(a.kept, at, func(e inMemory[E], at time.Time) int { return e.At.Compare(at) })
	for i := range a.kept[from:] {
		each(&a.kept[from+i].is)
	}
}

func (a *Archive[E]) EachKept(do func(*E)) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for i := range a.kept {
		do(&a.kept[i].is)
	}
}

func (a *Archive[E]) Empty() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return len(a.kept) == 0 && len(a.lost) == 0
}

func (a *Archive[E]) Listed() ([]Filing, error) {
	if a.dir == "" {
		a.mu.RLock()
		defer a.mu.RUnlock()
		var out []Filing
		for _, e := range a.kept {
			out = append(out, e.Filing)
		}
		return out, nil
	}
	entries, err := os.ReadDir(a.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []Filing
	for _, e := range entries {
		id, isJSON := strings.CutSuffix(e.Name(), ext)
		if at, err := Stamped(id); isJSON && err == nil {
			out = append(out, Filing{id, at})
		}
	}
	slices.SortFunc(out, func(x, y Filing) int { return cmp.Or(x.At.Compare(y.At), strings.Compare(x.ID, y.ID)) })
	return out, err
}

func (a *Archive[E]) read(id string) (E, error) {
	var e E
	b, err := os.ReadFile(a.path(id))
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(b) == 0 {
		return e, fmt.Errorf("%w: %s", ErrNone, id)
	}
	if err == nil {
		err = json.Unmarshal(b, &e)
	}
	if err != nil {
		return e, fmt.Errorf("%s can't be read: %w", a.path(id), err)
	}
	return e.FiledAs(id), nil
}

func (a *Archive[E]) index(id string) int {
	for i, e := range slices.Backward(a.kept) {
		if e.ID == id {
			return i
		}
	}
	return -1
}

func (a *Archive[E]) path(id string) string { return filepath.Join(a.dir, id+ext) }

func (e inMemory[E]) order(as inMemory[E]) int {
	if by := e.At.Compare(as.At); by != 0 {
		return by
	}
	named, asNamed := e.named(), as.named()
	return cmp.Or(named.Compare(asNamed), strings.Compare(e.ID, as.ID))
}

const (
	utcStamp   = "2006-01-02T150405.999999999Z"
	localStamp = "2006-01-02T150405"
	ext        = ".json"
)

var formerNotificationID = regexp.MustCompile(`^(\d{8}T\d{6})-[0-9a-f]{16}$`)

func stamp(at time.Time) string { return at.UTC().Format(utcStamp) }

func Stamp(at time.Time) string { return stamp(at.Truncate(time.Second)) }

func Stamped(id string) (time.Time, error) {
	at, err := time.Parse(utcStamp, id)
	if err != nil {
		at, err = time.ParseInLocation(localStamp, id, time.Local)
	}
	if former := formerNotificationID.FindStringSubmatch(id); err != nil && former != nil {
		at, err = time.Parse("20060102T150405", former[1])
	}
	return at, err
}
