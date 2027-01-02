package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type migration func(a *App, s secrets.Store) error

var migrations = []migration{
	moveStreamPaths,
	renameStreamInstalls,
	renameStreamFiles,
	renameStreamTrust,
	renameStreamState,
	retired,
	renameNotificationStreams,
	renameHistory,
	migrateSettings,
	migratePrompts,
	liveStreams,
	hookStreams,
	runningScripts,
	moveSecrets,
	originKeys,
	installKinds,
	oneRunList,
	retired,
	completeRecords,
	notificationSources,
	unmetByName,
	notificationTargets,
	automationsFolder,
	remoteStreamCopies,
	setupNotifications,
	notificationWords,
	writesAsCalls,
	runFactsApart,
	noRedFile,
	noStatusFile,
	oneStateFile,
	locksInMemory,
	appRecordsInState,
	permissionsInMemory,
	remotesFollowedOnly,
	noDaemonFiles,
	reactorsFromTheirFirstTree,
	gapMarksInState,
	appEventsBuiltIn,
	gapsAndSpendFromHistory,
	clockInState,
	streamStateInState,
	notificationsOnTheirNodes,
	openRedsOnTheReporter,
	retired,
	notifyTheAppsOwn,
	stateFiles,
	automationsOwnState,
	programDataByName,
	programSecretsByName,
	memoriesOfEach,
	onlyWhatCantBeRebuilt,
	streamsRememberInTheirLogs,
	noStateFile,
	whichHeardPings,
	redsOnTheirThings,
	remotesAsFiles,
	pluginsInFolders,
	retired,
	whatWaitedIsAList,
	nothingKeptBesideTheGraph,
	statusLineCarriesMine,
	apiAsAProvider,
	apfelOffOllamasPort,
	limitsWithTheirProvider,
	eachPromptListsItsProviders,
	spendOnItsProvider,
	theToDoListIsGone,
	whatWaitedOnStreamsIsNotRun,
	eachIsOnSince,
}

func retired(*App, secrets.Store) error { return nil }

func (l Layout) sees(those ...Store) error {
	for _, of := range those {
		if _, err := l.namesIn(of, func() bool { return l.hadSome(of) }); err != nil {
			return notSeen{err}
		}
	}
	return nil
}

func (l Layout) hadSome(of Store) bool {
	saved := atomicfile.States{}
	for key, raw := range l.savedOfThings() {
		saved[key] = raw
	}
	return hadAFile(of, saved)
}

func (l Layout) Migrated() string { return l.in("migrated") }

func (l Layout) migrate(s secrets.Store, g *graph) error {
	if _, err := os.Stat(l.Data()); err != nil || migratedUpTo(l) == len(migrations) && !exists(l.MigrationLeft()) {
		return nil
	}
	unlock, err := filelock.Lock(filepath.Join(l.Locks(), "migrate.lock"), true)
	if err != nil {
		return err
	}
	defer unlock()
	if err := l.migratedByNewer(); err != nil {
		return err
	}
	a := &App{Layout: l, graph: g}
	var was map[int][]string
	left := map[int][]string{}
	run := func(i int) error {
		err := migrations[i](a, s)
		if errors.Is(err, errWaitsForStart) && len(was[i]) > 0 {
			left[i] = was[i]
			return nil
		}
		var kept []string
		for _, e := range joined(err) {
			if errors.As(e, new(leftItem)) {
				kept = append(kept, e.Error())
				continue
			}
			return err
		}
		if len(kept) > 0 {
			left[i] = kept
		}
		return nil
	}
	stopped := func(err error) error {
		return errors.Join(fmt.Errorf("converting what an earlier version left: %w", err), streamsRememberInTheirLogs(a, s), l.writeLeft(left))
	}
	from := migratedUpTo(l)
	if b, err := os.ReadFile(l.MigrationLeft()); err == nil && json.Unmarshal(b, &was) == nil {
		steps := slices.Sorted(maps.Keys(was))
		for _, i := range steps {
			if i < from {
				left[i] = was[i]
			}
		}
		for _, i := range steps {
			if i >= from {
				continue
			}
			delete(left, i)
			if err := run(i); err != nil {
				left[i] = was[i]
				return stopped(err)
			}
		}
	}
	for i := from; i < len(migrations); i++ {
		if err := run(i); err != nil {
			return errors.Join(stopped(err), atomicfile.Write(l.Migrated(), []byte(strconv.Itoa(i))))
		}
	}
	return errors.Join(l.writeLeft(left), atomicfile.Write(l.Migrated(), []byte(strconv.Itoa(len(migrations)))))
}

func (l Layout) migratedByNewer() error {
	if migratedUpTo(l) <= len(migrations) {
		return nil
	}
	return &said.Error{Text: said.T("the data folder was converted by a newer version of ", product.Name, " than this one (", product.Version,
		"), so this one runs nothing and leaves it as it is")}
}

type leftItem struct{ err error }

func (e leftItem) Error() string { return e.err.Error() }
func (e leftItem) Unwrap() error { return e.err }

func leftAsIs(err error) error {
	if err == nil {
		return nil
	}
	return leftItem{err}
}

func joined(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range j.Unwrap() {
			out = append(out, joined(e)...)
		}
		return out
	}
	if err == nil {
		return nil
	}
	return []error{err}
}

func (a *App) convertsWhatWasLeft() conversion {
	is := conversion{a.converts(), a.Layout.leftUnconverted()}
	if is.failed != nil {
		logf("migrating what an earlier version left: %v", is.failed)
	}
	return is
}

func (a *App) converts() error {
	if err := a.Layout.migrate(a.Plugins.Secrets, nil); err != nil || !exists(a.Layout.MigrationLeft()) {
		return err
	}
	return a.convertsWith(newGraph())
}

func (a *App) convertsWith(g *graph) error {
	NewApp(a.Layout, a.Plugins.Secrets).hold(g).startsFrom(context.Background(), conversion{})
	defer g.sequencer.Close()
	if err := g.readSaved(); err != nil {
		logf("loading what an earlier version left: %v", err)
	}
	failed := a.Layout.migrate(a.Plugins.Secrets, g)
	if err := g.save(); err != nil {
		logf("saving what an earlier version left: %v", err)
	}
	return failed
}

var errLeftForDaemon = errors.New("left for the daemon, which moves it as it next loads what's installed")

var errWaitsForStart = errors.New("moved when the daemon next starts, before it loads what's installed")

func (a *App) state() (*graph, error) {
	if a.graph == nil {
		return nil, errLeftForDaemon
	}
	return a.graph, nil
}

func (g *graph) hasWrittenFiles() error {
	is, err := g.app.Layout.look(g.dataFolder().onDisk(), g.untaken.all())
	return errors.Join(err, g.appliesAndSettles(context.Background(), &changeOf[*dataFolder]{g.dataFolder(), nowThere(is)}))
}

var errNoneMoved = errors.New("none of them moved")

func (l Layout) outOfTheConfig(section, each string, asAFile func(name, entry *yaml.Node) error) error {
	raw, err := os.ReadFile(l.Config())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	of := func(err error) error { return leftAsIs(fmt.Errorf("the config's %s: %w", section, err)) }
	var sections map[string]yaml.Node
	switch {
	case err != nil:
		return of(err)
	case !regexp.MustCompile(`(?m)^["']?` + section + `["']?[ \t]*:`).Match(raw):
		return nil
	}
	if err := yaml.Unmarshal(raw, &sections); err != nil {
		return of(err)
	}
	if _, there := sections[section]; !there {
		return nil
	}
	var left error
	err = yamlfile.Edit(l.Config(), func(root *yaml.Node) error {
		if err := yamlfile.WithoutAliases(root); err != nil {
			return err
		}
		named := yamlfile.Get(root, section)
		entries := slices.Clone(named.Content)
		if named.Kind != yaml.MappingNode && named.Tag != "!!null" {
			return errors.New("they aren't a mapping of names")
		}
		for i := 0; i+1 < len(entries); i += 2 {
			name, entry := entries[i], yamlfile.Copy(entries[i+1])
			entry.HeadComment = name.HeadComment
			if err := asAFile(name, entry); err != nil {
				left = errors.Join(left, leftAsIs(fmt.Errorf("the config's %s %s: %w", each, name.Value, err)))
				continue
			}
			yamlfile.Delete(named, name.Value)
		}
		switch len(named.Content) {
		case 0:
			yamlfile.Delete(root, section)
		case len(entries):
			return errNoneMoved
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNoneMoved) {
		left = errors.Join(left, of(err))
	}
	return left
}

func (l Layout) MigrationLeft() string { return l.in("migration-left.json") }

func (l Layout) writeLeft(left map[int][]string) error {
	if len(left) == 0 {
		if err := os.Remove(l.MigrationLeft()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return atomicfile.WriteJSON(l.MigrationLeft(), left)
}

func (l Layout) leftUnconverted() []string {
	var left map[int][]string
	b, err := os.ReadFile(l.MigrationLeft())
	if err != nil || l.migratedByNewer() != nil || json.Unmarshal(b, &left) != nil {
		return nil
	}
	var out []string
	for _, i := range slices.Sorted(maps.Keys(left)) {
		for _, text := range left[i] {
			if !slices.Contains(out, text) {
				out = append(out, text)
			}
		}
	}
	return out
}

func migratedUpTo(l Layout) int {
	b, err := os.ReadFile(l.Migrated())
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

func (a *App) keepingUnedited(change func() error) error {
	recs, err := a.formerRecords()
	if err != nil {
		return err
	}
	unedited := map[string]installs.Record{}
	for name, rec := range recs {
		if h, err := a.hashAnywhere(name); err == nil && h == rec.Installed {
			unedited[name] = rec
		}
	}
	changed := change()
	for name, rec := range unedited {
		if h, err := a.hashAnywhere(name); err == nil {
			rec.Installed = h
			unedited[name] = rec
		}
	}
	return errors.Join(changed, a.keepFormerRecords(unedited))
}

func (a *App) formerRecords() (map[string]installs.Record, error) {
	f, err := a.formerInstalls().Load()
	if err != nil {
		return nil, err
	}
	if a.graph != nil {
		for o := range all[needsTrust](a.graph) {
			if rec := o.installed().template.Load(); rec != nil {
				f.Installs[o.Name()] = *rec
			}
		}
	}
	return f.Installs, nil
}

func (a *App) keepFormerRecords(recs map[string]installs.Record) error {
	if a.graph != nil {
		return a.graph.writer.apply(migrated(func(w state.Write) error {
			for name, rec := range recs {
				if o := a.graph.installedOwner(name); o != nil {
					o.installed().template.Store(w, &rec)
				}
			}
			return nil
		}))
	}
	if len(recs) == 0 {
		return nil
	}
	return a.formerInstalls().Change(func(f *installs.File) error {
		maps.Copy(f.Installs, recs)
		return nil
	})
}

func (a *App) savedSays(what string) bool {
	if g := a.graph; g != nil {
		for _, raw := range g.untaken.all() {
			if bytes.Contains(raw, []byte(what)) {
				return true
			}
		}
		return false
	}
	files := a.Layout.savedOfThings()
	files[a.Layout.formerState()], _ = os.ReadFile(a.Layout.formerState())
	for _, raw := range files {
		if bytes.Contains(raw, []byte(what)) {
			return true
		}
	}
	return false
}

func (l Layout) formerState() string { return l.in("state.json") }

func (l Layout) readFormerState() (atomicfile.States, error) {
	states, err := atomicfile.ReadStates(l.formerState())
	if err == nil || errors.As(err, new(*fs.PathError)) {
		return states, err
	}
	return atomicfile.States{}, l.setAside(l.formerState(), false, "state.json couldn't be read, so nothing it held is loaded: "+err.Error())
}

func (l Layout) writeFormerState(states atomicfile.States) error {
	if len(states) == 0 {
		return removeIfThere(l.formerState())
	}
	return atomicfile.Save(l.formerState(), states)
}

func (a *App) moveOut(key string, convert func(raw json.RawMessage) error) error {
	states, err := a.Layout.readFormerState()
	raw, held := states[key]
	if err != nil || !held {
		return leftAsIs(err)
	}
	if err := convert(raw); err != nil {
		return leftAsIs(fmt.Errorf("state.json's entry for %s: %w", key, err))
	}
	delete(states, key)
	return a.Layout.writeFormerState(states)
}

func (a *App) moveOutToTheGraph(key string, convert func(g *graph, raw json.RawMessage) error) error {
	return a.moveOut(key, func(raw json.RawMessage) error {
		g, err := a.state()
		if err != nil {
			return err
		}
		if err := convert(g, raw); err != nil {
			return err
		}
		return g.save()
	})
}

func (a *App) rewrite(name, path string, raw, to []byte, edit func(*trust.Approval)) error {
	return a.keepingUnedited(func() error {
		if err := atomicfile.Write(path, to); err != nil {
			return err
		}
		f, err := formerTrust(a.Layout)
		rec, ok := f.Routines[name]
		if err != nil || !ok {
			return err
		}
		ap := rec.Approval
		sum := description(ap)
		if sum == nil || *sum != programs.ChecksumText(string(raw)) {
			return nil
		}
		*sum = programs.ChecksumText(string(to))
		if edit != nil {
			edit(&ap)
		}
		f.Routines[name] = trust.Record{Approval: ap.Normalized(), TrustedAt: time.Now()}
		return atomicfile.WriteJSON(a.Layout.formerTrust(), f)
	})
}

type formerTrustFile struct {
	SchemaVersion int                     `json:"schemaVersion"`
	Routines      map[string]trust.Record `json:"routines"`
}

func formerTrust(l Layout) (formerTrustFile, error) {
	f := formerTrustFile{SchemaVersion: 1, Routines: map[string]trust.Record{}}
	raw, err := os.ReadFile(l.formerTrust())
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &f)
	}
	if f.Routines == nil {
		f.Routines = map[string]trust.Record{}
	}
	return f, err
}

func description(ap trust.Approval) *string {
	switch {
	case ap.Program != nil:
		return &ap.Program.Description
	case ap.Stream != nil:
		return &ap.Stream.Description
	case ap.ExternalApp != nil:
		return &ap.ExternalApp.Description
	}
	return nil
}

func folders(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func editRecord(path string, needles []string, edit func(v any) bool) error {
	if !exists(path + ".lock") {
		defer func() { _ = os.Remove(path + ".lock") }()
	}
	return editJSON(path, needles, edit)
}

func editJSON(path string, needles []string, edit func(v any) bool) error {
	if !exists(path) {
		return nil
	}
	return atomicfile.Locked(path, func() error {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !containsAny(raw, needles) {
			return err
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		var v any
		if d.Decode(&v) != nil || !edit(v) {
			return nil
		}
		return atomicfile.WriteJSON(path, v)
	})
}

func containsAny(raw []byte, needles []string) bool {
	for _, n := range needles {
		if bytes.Contains(raw, []byte(n)) {
			return true
		}
	}
	return false
}

func field(v any, key string) any {
	m, _ := v.(map[string]any)
	return m[key]
}

func items(v any) []any {
	switch v := v.(type) {
	case []any:
		return v
	case map[string]any:
		out := make([]any, 0, len(v))
		for _, x := range v {
			out = append(out, x)
		}
		return out
	}
	return nil
}

func renamed(v any, from, to string) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	was, ok := m[from]
	if !ok {
		return false
	}
	if now, has := m[to]; !has || now == "" || now == nil {
		m[to] = was
	}
	delete(m, from)
	return true
}

func replaced(v any, key, from, to string) bool {
	m, ok := v.(map[string]any)
	if !ok || m[key] != from {
		return false
	}
	m[key] = to
	return true
}

func editKey(text, key string, edit func(value string) string) string {
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		rest, ok := strings.CutPrefix(line, key+":")
		if !ok {
			continue
		}
		j := i + 1
		for j < len(lines) && (strings.TrimSpace(lines[j]) == "" || strings.HasPrefix(lines[j], " ") || strings.HasPrefix(lines[j], "\t")) {
			j++
		}
		value := rest + strings.Join(lines[i+1:j], "")
		return strings.Join(lines[:i], "") + key + ":" + edit(value) + strings.Join(lines[j:], "")
	}
	return text
}

type migrated func(w state.Write) error

func (change migrated) apply(w state.Write, _ *graph) error { return change(w) }

func (g *graph) edit(key string, change func(saved json.RawMessage) (json.RawMessage, error)) error {
	return g.changesSaved(func(w state.Write, is atomicfile.States) (err error) {
		raw := is[key]
		o, kept := g.exists.At(key).(savedThing)
		if kept {
			if raw, err = json.Marshal(o.saved()); err != nil {
				return err
			}
		}
		if is[key], err = change(raw); err != nil || !kept {
			return err
		}
		return o.restore(w, is, key)
	})
}

func (l Layout) isAThing(key string) bool {
	for _, s := range stores {
		if name, ok := strings.CutPrefix(key, s.key("")); ok {
			if _, own := builtIn(name); own && s == Streams && l.storeHaving(name) != Streams {
				return false
			}
			return names.Valid(name)
		}
	}
	return false
}

func (l Layout) storeHaving(name string) Store {
	for _, s := range stores {
		if names, _ := s.names(l); s.sharesNames() && slices.Contains(names, name) {
			return s
		}
	}
	return nil
}

func (l Layout) hashOnDisk(name string) (string, error) {
	s := l.storeHaving(name)
	if s == nil {
		return "", fmt.Errorf("nothing named %q is installed", name)
	}
	return contentsAt(s.file(l, name))
}
