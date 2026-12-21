package notifier_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/notifier"
)

func run(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := notifier.NewCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(append([]string{"--dir", dir}, args...))
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

func must(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := run(t, dir, args...)
	if err != nil {
		t.Fatalf("%s: %v", strings.Join(args, " "), err)
	}
	return out
}

func decode[T any](t *testing.T, raw string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return v
}

func listed(t *testing.T, dir string, args ...string) []notifier.Notice {
	t.Helper()
	return decode[notifier.Listed](t, must(t, dir, append([]string{"list", "--json"}, args...)...)).Notices
}

func ids(ns []notifier.Notice) []string {
	out := []string{}
	for _, n := range ns {
		out = append(out, n.ID)
	}
	return out
}

func TestASentNoticeIsKeptAndARepeatChangesNothing(t *testing.T) {
	dir := t.TempDir()
	sent := decode[notifier.Notice](t, must(t, dir, "send", "--json", "--id", "req-7", "--title", "Ana asked for a review",
		"--body", "the parser change", "--link", "https://example.com/pr/7", "--button", "Acknowledge=app:ack?id=req-7",
		"--urgent", "--stays", "--tag", "run"))
	again := decode[notifier.Notice](t, must(t, dir, "send", "--json", "--id", "req-7", "--title", "something else"))
	if again.Title != "Ana asked for a review" || again.Changed != sent.Changed {
		t.Errorf("a repeat send changed the notice: %+v, was %+v", again, sent)
	}
	list := listed(t, dir)
	if len(list) != 1 {
		t.Fatalf("listed %v, want only req-7", ids(list))
	}
	n := list[0]
	if n.Body != "the parser change" || n.Link != "https://example.com/pr/7" || !n.Urgent || !n.Stays ||
		len(n.Buttons) != 1 || n.Buttons[0].Label != "Acknowledge" || len(n.Tags) != 1 || n.Delivered != nil {
		t.Errorf("listed %+v", n)
	}
	if mine := strings.TrimSpace(must(t, dir, "send", "--title", "Build done")); mine == "" || mine == "req-7" {
		t.Errorf("a notice with no ID of its own got %q", mine)
	}
}

func TestANoticeIsShownAndAnsweredOnce(t *testing.T) {
	dir := t.TempDir()
	must(t, dir, "send", "--id", "first", "--title", "first", "--at", time.Now().Add(-time.Hour).Format(time.RFC3339))
	must(t, dir, "send", "--id", "second", "--title", "second", "--button", "Yes=https://example.com/yes")
	must(t, dir, "send", "--id", "third", "--title", "third")
	if got := ids(listed(t, dir, "--pending")); strings.Join(got, " ") != "first second third" {
		t.Errorf("pending, oldest first: %v", got)
	}
	if got := ids(listed(t, dir)); strings.Join(got, " ") != "third second first" {
		t.Errorf("all, newest first: %v", got)
	}
	marker := listed(t, dir, "--id", "third")[0].Changed

	if _, err := run(t, dir, "delivered", "first", "missing"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("an unknown notice delivered: %v", err)
	}
	shown := listed(t, dir, "--id", "first")[0].Delivered
	must(t, dir, "delivered", "first")
	if again := listed(t, dir, "--id", "first")[0].Delivered; shown == nil || !again.Equal(*shown) {
		t.Errorf("delivered at %v, then %v: only the first time is kept", shown, again)
	}
	first := decode[notifier.Notice](t, must(t, dir, "chose", "--json", "second", "Yes"))
	again := decode[notifier.Notice](t, must(t, dir, "chose", "--json", "second", "Yes"))
	if first.Buttons[0].Chosen == nil || !again.Buttons[0].Chosen.Equal(*first.Buttons[0].Chosen) || again.Changed != first.Changed {
		t.Errorf("chose Yes twice: %+v then %+v", first.Buttons[0], again.Buttons[0])
	}
	if _, err := run(t, dir, "chose", "second", "No"); err == nil {
		t.Error("a button it doesn't have was chosen")
	}
	must(t, dir, "chose", "third")

	if got := ids(listed(t, dir, "--pending")); len(got) != 0 {
		t.Errorf("still pending after being shown or answered: %v", got)
	}
	if got := ids(listed(t, dir, "--since", fmt.Sprint(marker))); strings.Join(got, " ") != "third second first" {
		t.Errorf("changed since the third was sent: %v", got)
	}
}

func TestWhatsKeptIsTheLastDaysAndWhatStaysUnanswered(t *testing.T) {
	dir := t.TempDir()
	twoDaysAgo := time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
	must(t, dir, "send", "--id", "old", "--title", "old", "--at", twoDaysAgo)
	must(t, dir, "send", "--id", "waiting", "--title", "waiting", "--stays", "--at", twoDaysAgo)
	if _, err := run(t, dir, "--keep-days", "1", "send", "--title", "older than kept", "--at", twoDaysAgo); err == nil {
		t.Error("a notice older than what's kept was taken")
	}
	must(t, dir, "--keep-days", "1", "send", "--title", "new")
	if got := ids(listed(t, dir, "--tag", "")); len(got) != 2 || got[1] != "waiting" {
		t.Errorf("after a write keeping one day: %v, want the new one and the one that stays", got)
	}
	must(t, dir, "--keep-days", "1", "chose", "waiting")
	if got := listed(t, dir); len(got) != 1 {
		t.Errorf("after the one that stayed was answered: %v", ids(got))
	}
}

func TestASendIsRefusedForWhatIt(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"--body", "no title"},
		{"--title", "x", "--link", "not a link"},
		{"--title", "x", "--button", "No link="},
		{"--title", "x", "--button", "A=https://a.example", "--button", "A=https://b.example"},
		{"--title", "x", "--button", "1=a:1", "--button", "2=a:2", "--button", "3=a:3", "--button", "4=a:4"},
		{"--title", "x", "--at", time.Now().Add(time.Hour).Format(time.RFC3339)},
		{"--title", "x", "--id", "../escape"},
	} {
		if _, err := run(t, dir, append([]string{"send"}, args...)...); err == nil {
			t.Errorf("send %v was taken", args)
		}
	}
	if got := listed(t, dir); len(got) != 0 {
		t.Errorf("refused sends left %v", ids(got))
	}
}

func TestWritersAtOnceEachGetTheirTurn(t *testing.T) {
	dir := t.TempDir()
	const writers = 20
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := range writers {
		wg.Go(func() {
			if _, err := run(t, dir, "send", "--id", fmt.Sprintf("n%d", i), "--title", "at once"); err != nil {
				errs <- err
			}
			if _, err := run(t, dir, "delivered", fmt.Sprintf("n%d", i)); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	list := listed(t, dir)
	newest := uint64(0)
	seen := map[uint64]bool{}
	for _, n := range list {
		newest = max(newest, n.Changed)
		if seen[n.Changed] || n.Delivered == nil {
			t.Errorf("%s: changed %d (twice?), delivered %v", n.ID, n.Changed, n.Delivered)
		}
		seen[n.Changed] = true
	}
	if len(list) != writers || newest != 2*writers {
		t.Errorf("%d notices, newest change %d; want %d and %d", len(list), newest, writers, 2*writers)
	}
}

func TestTheStatusSaysWhatsWrong(t *testing.T) {
	dir := t.TempDir()
	if h := decode[notifier.Health](t, must(t, dir, "status", "--json")); len(h.Problems) != 0 {
		t.Errorf("a new folder: %+v", h)
	}
	must(t, dir, "send", "--id", "fine", "--title", "fine")
	if err := os.WriteFile(filepath.Join(dir, "notices", "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := decode[notifier.Health](t, must(t, dir, "status", "--json"))
	if len(h.Problems) != 1 || h.Problems[0].Severity != "attention" || !strings.Contains(h.Problems[0].What, "broken.json") {
		t.Errorf("with a notice it can't read: %+v", h)
	}
	if got := ids(listed(t, dir)); len(got) != 1 {
		t.Errorf("listed %v beside a broken notice", got)
	}

	file := filepath.Join(t.TempDir(), "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h = decode[notifier.Health](t, must(t, file, "status", "--json"))
	if len(h.Problems) == 0 || h.Problems[0].Severity != "error" {
		t.Errorf("a folder that's a file: %+v", h)
	}
}

func TestASessionSendsListsAndHearsAnotherWriter(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server, client := sdk.NewInMemoryTransports()
	if _, err := notifier.Server(ctx, notifier.Open(dir, notifier.DefaultKeep)).Connect(ctx, server, nil); err != nil {
		t.Fatal(err)
	}
	heard := make(chan string, 10)
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, &sdk.ClientOptions{
		ResourceUpdatedHandler: func(_ context.Context, req *sdk.ResourceUpdatedNotificationRequest) { heard <- req.Params.URI },
	}).Connect(ctx, client, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	call := func(name string, args any, out any) {
		t.Helper()
		res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", name, err, res.Content[0])
		}
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatal(err)
		}
	}
	var sent notifier.Notice
	call("send", map[string]any{"id": "s1", "title": "from a session", "buttons": []map[string]any{{"label": "Open", "link": "https://example.com"}}}, &sent)
	var list notifier.Listed
	call("list", map[string]any{"pending": true}, &list)
	if len(list.Notices) != 1 || list.Notices[0].ID != "s1" || list.Notices[0].Buttons[0].Label != "Open" {
		t.Errorf("listed %+v", list)
	}
	var chosen notifier.Notice
	call("chose", map[string]any{"id": "s1", "button": "Open"}, &chosen)
	if chosen.Buttons[0].Chosen == nil {
		t.Errorf("chose Open: %+v", chosen)
	}
	health, err := session.ReadResource(ctx, &sdk.ReadResourceParams{URI: notifier.HealthURI})
	if err != nil || decode[notifier.Health](t, health.Contents[0].Text).Problems == nil {
		t.Errorf("health: %v %+v", err, health)
	}

	hear := func(what string) {
		t.Helper()
		select {
		case uri := <-heard:
			if uri != notifier.NoticesURI {
				t.Errorf("heard %s changed", uri)
			}
		case <-ctx.Done():
			t.Fatal("the session never heard " + what)
		}
	}
	if err := session.Subscribe(ctx, &sdk.SubscribeParams{URI: notifier.NoticesURI}); err != nil {
		t.Fatal(err)
	}
	hear("that it subscribed")
	must(t, dir, "send", "--title", "from another writer")
	hear("of another writer's notice")
	marker, err := session.ReadResource(ctx, &sdk.ReadResourceParams{URI: notifier.NoticesURI})
	if err != nil {
		t.Fatal(err)
	}
	if got := decode[notifier.Changes](t, marker.Contents[0].Text).Changed; got != 3 {
		t.Errorf("the newest change is %d, want 3 (a send, a choice, another's send)", got)
	}
}
