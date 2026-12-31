//go:build unix

package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const pidStream = "echo $$ > pid.tmp && mv pid.tmp pid\nexec sleep 60\n"

func streamPID(a *App, name string) int {
	b, err := os.ReadFile(filepath.Join(a.Layout.StreamData(name), "pid"))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid == 0 || syscall.Kill(pid, 0) != nil {
		return 0
	}
	return pid
}

func statusHook(a *App, hook string) *runstatus.Entry {
	asker := NewClient(a.Layout)
	v, err := asker.HookView(hook)
	if err != nil {
		return nil
	}
	return &v.Entry
}

func startDaemon(t *testing.T, a *App, hook string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx, nil) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	waitUntil(t, "the daemon's first pass", func() bool {
		return statusHook(a, hook) != nil
	})
	time.Sleep(300 * time.Millisecond)
}

func within(t *testing.T, what string, since time.Time, cond func() bool) {
	t.Helper()
	for time.Since(since) < 1500*time.Millisecond {
		if cond() {
			t.Logf("%s after %s", what, time.Since(since).Round(time.Millisecond))
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s: not within 1.5s of the change (the next pass is %s away)", what, occurrence.TickEvery)
}

func TestChangesTakeEffectAtOnce(t *testing.T) {
	fake := fakePermissions(t, map[string]permissions.Status{"full-disk-access": permissions.Missing})
	poll := followPoll
	followPoll = 50 * time.Millisecond
	t.Cleanup(func() { followPoll = poll })
	a := testApp(t)
	addStream(t, a, "mail", "executable: ./watch\nmode: live\npermissions: [full-disk-access]\n", pidStream)
	addOnEvents(t, a, "on-mail", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: mail}\n", "true\n")
	setEnabled(t, a, "on-mail", false)
	startDaemon(t, a, "on-mail")
	within(t, "run status says it's on", setEnabled(t, a, "on-mail", true), func() bool { h := statusHook(a, "on-mail"); return h != nil && h.Enabled })
	time.Sleep(200 * time.Millisecond)
	if streamPID(a, "mail") != 0 {
		t.Fatal("a stream runs without the permission it needs")
	}
	out, err := NewClient(a.Layout).RequestPermission(context.Background(), "full-disk-access")
	if err != nil || out.Asked {
		t.Fatalf("%+v %v", out, err)
	}
	fake.set("full-disk-access", permissions.Granted)
	within(t, "the stream started", time.Now(), func() bool { return streamPID(a, "mail") != 0 })
	if report, err := asked(a).PermissionReport(true); err != nil || !slices.ContainsFunc(report.Permissions, func(p PermissionFacts) bool {
		return p.Permission == "full-disk-access" && p.State == permissions.Granted
	}) {
		t.Fatalf("recorded %+v %v", report, err)
	}
	pid := streamPID(a, "mail")
	at := setEnabled(t, a, "on-mail", false)
	within(t, "run status says it's off", at, func() bool { h := statusHook(a, "on-mail"); return h != nil && !h.Enabled })
	within(t, "the stream stopped", at, func() bool { return syscall.Kill(pid, 0) != nil })
}

func TestDoctorSeesASignInMadeAfterTheDaemonStarted(t *testing.T) {
	a := testApp(t)
	notDue := fmt.Sprintf("0 %d * * *", (time.Now().Hour()+12)%24)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \""+notDue+"\"\nsecrets:\n  - name: token\n", "true\n")
	startDaemon(t, a, "backup")
	if h := statusHook(a, "backup"); h == nil || h.Health != runstatus.HealthError {
		t.Fatalf("not red before signing in: %+v", h)
	}
	x, _ := a.InstalledAutomation("backup")
	if err := a.Plugins.Secrets.Set(SecretKey(x.Store().secretPrefix(), "backup", "token"), "t"); err != nil {
		t.Fatal(err)
	}
	s, err := NewClient(a.Layout).Status(context.Background(), StatusQuery{Check: true, Detail: runstatus.DetailAll})
	if err != nil || published(&s.Status, "automation:backup").Status.Health == runstatus.HealthError || slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool { return strings.Contains(r.Text, "isn't signed in") }) {
		t.Fatalf("status --check didn't check the sign-in again first: %+v %v", s, err)
	}
}

func TestAnAutomationDeletedByHandLeavesTheDaemon(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n")
	startDaemon(t, a, "backup")
	x, err := a.InstalledAutomation("backup")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(x.Path())); err != nil {
		t.Fatal(err)
	}
	within(t, "it left run status", time.Now(), func() bool { return statusHook(a, "backup") == nil })
}

func TestADeletedAutomationLeavesNoToDoList(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 1 1 *\"\neach-run: stands-alone\n", "true\n")
	missed := time.Now().Add(-time.Hour).Truncate(time.Hour)
	runs := ok(history.Runs(a.Layout.History(), "backup", archive.Keep[history.Entry]{}))(t)
	ok(runs.Append(wasPassedOver(occurrence.At("backup", occurrence.OnEvent, missed)).asALine()))(t)
	items := ok(todo.Open(a.Layout.ToDo("backup")))(t)
	must(t, items.Add(todo.ForTime(missed.Add(time.Hour), missed)))
	startDaemon(t, a, "backup")
	if h := statusHook(a, "backup"); h == nil || h.Gaps != 1 {
		t.Fatalf("its gap: %+v", h)
	}
	if _, err := asked(a).Delete(Hooks, "backup"); err != nil {
		t.Fatal(err)
	}
	if left := ok(todo.Open(a.Layout.ToDo("backup")))(t).All(); len(left) != 0 {
		t.Fatalf("still on its list: %+v", left)
	}
}

func TestAStreamThatFailsIsRedBeforeTheNextPass(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", untilExists("fail")+"exit 1\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "true\n")
	setEnabled(t, a, "open-meet", true)
	startDaemon(t, a, "open-meet")
	failing := func() bool {
		s, err := NewClient(a.Layout).Status(context.Background(), StatusQuery{Detail: runstatus.DetailAll})
		return err == nil && slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool { return strings.HasPrefix(r.Text, "the stream cal is failing") })
	}
	if failing() {
		t.Fatal("failing before it failed")
	}
	if err := os.WriteFile(filepath.Join(a.Layout.StreamData("cal"), "fail"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	failed := time.Now()
	waitUntil(t, "the stream's failure", failing)
	if took := time.Since(failed); took > occurrence.TickEvery/3 {
		t.Fatalf("shown %s after it failed, as late as a pass", took)
	}
}

func TestWhatAPromptRunsWithShows(t *testing.T) {
	a := testApp(t)
	useModel(t, a, &fakeModel{})
	addOnEvents(t, a, "sorter", "sorter.prompt", "---\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	startDaemon(t, a, "sorter")
	asker := NewCommandsOwn(a.Layout, a.Plugins.Secrets)
	says := func(text string) bool {
		h := statusHook(a, "sorter")
		return h != nil && slices.ContainsFunc(h.Problems, func(r runstatus.Reason) bool { return strings.Contains(r.Text, text) })
	}
	set := func(key, value string) time.Time {
		t.Helper()
		if _, err := asker.SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
		return time.Now()
	}
	const gone = "doesn't exist"
	folder := t.TempDir()
	kept, moved := filepath.Join(folder, "kept"), filepath.Join(folder, "moved")
	if err := os.Mkdir(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	set("automations.sorter.folder", moved)
	if !says(gone) {
		t.Error("a folder that isn't there doesn't show once the setting is made")
	}
	set("automations.sorter.folder", kept)
	if says(gone) {
		t.Error("a folder that's there still shows as gone once the setting is made")
	}
	if err := os.Rename(kept, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := asker.Status(context.Background(), StatusQuery{Check: true}); err != nil || !says(gone) {
		t.Errorf("a folder deleted outside the app doesn't show once it's checked: %v", err)
	}
	set("automations.sorter.folder", moved)
	const noKey = "no API key is stored"
	if _, err := asker.AddProvider("anthropic", map[string]string{"url": api.AnthropicURL}, false); err != nil {
		t.Fatal(err)
	}
	within(t, "the backend's missing key shows", set("automations.sorter.llmProviders", "anthropic"), func() bool { return says(noKey) })
	signIn(t, asker, "anthropic")
	within(t, "the sign-in shows", time.Now(), func() bool { return !says(noKey) })
	const notServed = "no model is chosen"
	within(t, "a model the backend doesn't serve shows", time.Now(), func() bool { return says(notServed) })
	within(t, "the model it runs instead shows", set("providers.anthropic.model", "claude-some"), func() bool { return !says(notServed) })
}

type pastes struct{}

func (pastes) Secret(context.Context, string, string) (string, error) { return "k", nil }
func (pastes) SignIn(context.Context, string, string) (string, error) { return "", nil }
func (pastes) Say(string, ...any)                                     {}

func signIn(t *testing.T, o *CommandsOwn, name string) {
	t.Helper()
	set, err := o.SignIns()
	if err != nil {
		t.Fatal(err)
	}
	if err := set.Login(context.Background(), name, pastes{}); err != nil {
		t.Fatal(err)
	}
}

func TestANewSecretIsAskedForAndTakenAtOnce(t *testing.T) {
	a := testApp(t)
	const program = "executable: ./act\nwrites: false\n"
	addOnEvents(t, a, "backup", "program.yaml", program, "true\n")
	startDaemon(t, a, "backup")
	asker := NewCommandsOwn(a.Layout, a.Plugins.Secrets)
	signedOut := func() bool {
		h := statusHook(a, "backup")
		return h != nil && slices.ContainsFunc(h.Problems, func(r runstatus.Reason) bool { return strings.Contains(r.Text, "isn't signed in") })
	}
	needs := func(secrets string) {
		t.Helper()
		src := t.TempDir()
		writeExe(t, src, "act", "true\n")
		writeFile(t, filepath.Join(src, "program.yaml"), program+"secrets: ["+secrets+"]\n")
		if _, err := asker.Add(context.Background(), Hooks, "backup", filepath.Join(src, "program.yaml"), true); err != nil {
			t.Fatal(err)
		}
	}
	needs("{name: token}")
	if !signedOut() {
		t.Error("the secret it came to need isn't asked for once the command is done")
	}
	signIn(t, asker, "backup")
	if signedOut() {
		t.Error("the sign-in doesn't show once the command is done")
	}
	needs("{name: token}, {name: other}")
	if !signedOut() {
		t.Error("the second secret isn't asked for once the command is done")
	}
}

func TestAFolderThatDoesntAnswerHoldsUpNothingAPersonWaitsFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testApp(t)
		var looks atomic.Int32
		answers := make(chan bool)
		look := isAFolder
		moved, folder := t.TempDir(), t.TempDir()
		isAFolder = func(path string) bool {
			if path == moved {
				return true
			}
			looks.Add(1)
			return <-answers
		}
		t.Cleanup(func() { close(answers); isAFolder = look })
		useModel(t, a, &fakeModel{})
		addOnEvents(t, a, "sorter", "sorter.prompt", "---\nautonomator.llmProviders: [claude-code]\nautonomator.folder: "+folder+"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
		n := a.graph.automation("sorter")
		waits := func(long time.Duration) {
			t.Helper()
			began := time.Now()
			if err := a.graph.run(t.Context(), n.checker); !errors.Is(err, mainloop.ErrStuck) || time.Since(began) != long {
				t.Fatalf("waited %s: %v", time.Since(began), err)
			}
		}
		runs := func() error {
			r := dryRunOf(t.Context(), n)
			release, err := r.prepares(t.Context())
			if release != nil {
				release()
			}
			return err
		}
		says := func(when string, severity problem.Severity) {
			t.Helper()
			synctest.Wait()
			var of []problem.Problem
			for _, p := range verdictNow(n).Problems {
				if strings.Contains(p.What.String(), "folder") || strings.Contains(p.What.String(), "stuck") {
					of = append(of, p)
				}
			}
			if len(of) != 1 || of[0].Severity != severity || of[0].What.String() != "sorter: its folder "+folder+" doesn't answer" || !strings.Contains(of[0].Fix.String(), "automations.sorter.folder") || strings.Contains(of[0].Fix.String(), "restart") {
				t.Fatalf("%s: %+v", when, of)
			}
		}
		waits(folderAnswersWithin)
		says("never read", problem.Error)
		waits(0)
		if err := runs(); looks.Load() != 1 || !n.folderUnchecked() || err == nil || !strings.Contains(err.Error(), "doesn't answer") {
			t.Fatalf("still waiting: %d looks, a run said %v", looks.Load(), err)
		}
		answers <- true
		synctest.Wait()
		if err := runs(); err != nil || n.folderUnchecked() || len(n.assess().keepsItFromRunning()) > 0 {
			t.Fatalf("once it answers: %v, %+v", err, n.assess().keepsItFromRunning())
		}
		waits(folderAnswersWithin)
		if err := runs(); err != nil || len(n.assess().keepsItFromRunning()) > 0 {
			t.Fatalf("a folder that was there is said gone once it's slow: %v, %+v", err, n.assess().keepsItFromRunning())
		}
		says("there before", problem.Attention)
		if _, err := a.changeSettingHere(t.Context(), &settingChanged{Key: "automations.sorter.folder", Value: moved}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if n.folderUnchecked() || a.graph.loop.IsStuck(n.checker.Name()) {
			t.Fatalf("set to another folder: unchecked %t", n.folderUnchecked())
		}
	})
}

func TestOnlyAPromptWithAFolderIsChecked(t *testing.T) {
	a := testApp(t)
	const prompt = "autonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n"
	addOnEvents(t, a, "bare", "bare.prompt", "---\n"+prompt, "")
	addOnEvents(t, a, "housed", "housed.prompt", "---\nautonomator.folder: "+t.TempDir()+"\n"+prompt, "")
	checks := func(name string) (found []string) {
		for _, e := range verdictNow(a.graph.automation(name)).Elements {
			if strings.Contains(e.Name, "check") {
				found = append(found, e.Name)
			}
		}
		return found
	}
	if bare, housed := checks("bare"), checks("housed"); len(bare) != 0 || len(housed) != 1 {
		t.Fatalf("checks: %q without a folder, %q with one", bare, housed)
	}
}

func TestAPromptIsntJudgedByTheBackendChosenBefore(t *testing.T) {
	a := testApp(t)
	useModel(t, a, &fakeModel{})
	addOnEvents(t, a, "sorter", "sorter.prompt", "---\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	setEnabled(t, a, "sorter", true)
	red := func() (shown bool, notices []reporters.Notice) {
		t.Helper()
		s := a.graph.shownAt(t, time.Now())
		return problemSaying(s.Reaching(), "none of its providers") != nil, reporters.Told(s, a.graph.notifyTool().told())
	}
	read := func() {
		t.Helper()
		providerChecked(t, a)
	}
	takesTheProviderAway(t, a)
	read()
	if shown, notices := red(); !shown || len(notices) != 1 {
		t.Fatalf("with no backend: %v %+v", shown, notices)
	}
	choosesByHand(t, a, "claude-code")
	if shown, notices := red(); shown || len(notices) != 0 || saysOf(t, a, "provider:claude-code") != "Not checked yet" {
		t.Fatalf("the new one not read yet: %v %+v, and it says %q", shown, notices, saysOf(t, a, "provider:claude-code"))
	}
	read()
	if shown, notices := red(); shown || len(notices) != 0 {
		t.Fatalf("the new one read: %v %+v", shown, notices)
	}
}

func saysOf(t *testing.T, a *App, key string) string {
	t.Helper()
	s := a.graph.shownAt(t, time.Now())
	i := slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == key })
	return s.Nodes[i].Says.String()
}

func TestWhatComesBeforeAnEditMadeByHandIsCheckedStillRuns(t *testing.T) {
	a := testApp(t)
	answers := make(chan struct{})
	close(answers)
	m := &fakeModel{gate: answers}
	useModel(t, a, m)
	addStream(t, a, "cal", "mode: poll\nexecutable: ./watch\n", "true\n")
	was, is := t.TempDir(), t.TempDir()
	brief := func(folder string) string {
		return "---\nautonomator.folder: " + folder + "\nautonomator.schedule: \"0 * * * *\"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n"
	}
	addOnEvents(t, a, "brief", "brief.prompt", brief(was), "")
	addOnEvents(t, a, "sorter", "sorter.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	setEnabled(t, a, "brief", true)
	setEnabled(t, a, "sorter", true)
	takesTheProviderAway(t, a)
	providerChecked(t, a)
	p := pipelineOf(t, a)
	tick, hour := ticksOn(t, p), time.Now().Truncate(time.Hour)
	tick(hour.Add(-time.Minute))
	p.loop.Going.Wait()

	choosesByHand(t, a, "claude-code")
	writeFile(t, promptPath(a.Layout, "brief", brief(is)), listingProviders(brief(is)))
	told(t, a)
	if err := a.TrustNow("brief"); err != nil {
		t.Fatal(err)
	}
	if !verdictNow(usedProvider(a.graph)).DueACheck || saysOf(t, a, "automation:brief") != "Not checked yet" {
		t.Fatalf("checked before anything checked them: brief says %q", saysOf(t, a, "automation:brief"))
	}
	hear(p, "cal", event("standup", "meeting.started", time.Now()))
	tick(hour.Add(time.Second))
	p.loop.Going.Wait()
	for _, name := range []string{"brief", "sorter"} {
		if run := lastRunOf(a, name); run == nil || run.Outcome != runstatus.OutcomeSuccess {
			t.Errorf("%s: %+v", name, run)
		}
	}
	if says := saysOf(t, a, "automation:brief"); says == "Not checked yet" {
		t.Error("its folder isn't checked by its run")
	}
}

func TestABackendWhoseSettingsJustChangedHoldsNothingBack(t *testing.T) {
	a := testApp(t)
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	addOnEvents(t, a, "brief", "brief.prompt", "---\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	takesTheProviderAway(t, a)
	providerChecked(t, a)
	choosesByHand(t, a, "claude-code")
	if !verdictNow(usedProvider(a.graph)).DueACheck {
		t.Fatal("read before anything read it")
	}
	listening{t, a}.ran("brief")
	ok(asked(a).SetSetting("automations.brief.llmProviders", "test"))(t)
	if err := a.graph.needsTakenIn(a.graph.automation("brief")); err != nil {
		t.Fatalf("once a command changed the backend: %v", err)
	}
}
