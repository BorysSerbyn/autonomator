package push

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
)

const (
	WebPush = "web-push"
	Ntfy    = "ntfy"
)

const MaxTargets = 20

type Message struct {
	ID     string
	Core   string
	Title  string
	Body   string
	Path   string
	Tags   []string
	Urgent bool
}

type Target struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	URL    string    `json:"url"`
	P256dh string    `json:"p256dh,omitempty"`
	Auth   string    `json:"auth,omitempty"`
	Origin string    `json:"origin,omitempty"`
	Added  time.Time `json:"added"`
}

func (t Target) Shown() string {
	u, err := url.Parse(t.URL)
	if err != nil {
		return t.Kind
	}
	if t.Kind == WebPush {
		return "This browser, through " + u.Host
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

type Result struct {
	Sent, Failed, Dropped int
}

type Pusher struct {
	Client    *http.Client
	Off       bool
	Heartbeat string
	paths     config.Paths
	vapid     *vapid
	mu        sync.Mutex
}

func New(paths config.Paths, cfg config.Config) (*Pusher, error) {
	v, err := loadVAPID(paths.VAPID())
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Pusher{Client: client, Off: !cfg.Pushing(), Heartbeat: cfg.Heartbeat, paths: paths, vapid: v}, nil
}

func (p *Pusher) PublicKey() string { return p.vapid.public }

type stored struct {
	Targets []Target `json:"targets"`
}

func (p *Pusher) load() ([]Target, error) {
	b, err := os.ReadFile(p.paths.Targets())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s stored
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", p.paths.Targets(), err)
	}
	return s.Targets, nil
}

func (p *Pusher) change(edit func([]Target) ([]Target, error)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	list, err := p.load()
	if err != nil {
		return err
	}
	if list, err = edit(list); err != nil {
		return err
	}
	b, err := json.MarshalIndent(stored{Targets: list}, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFile(p.paths.Targets(), b, 0o600)
}

func (p *Pusher) Targets() ([]Target, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.load()
}

var ErrTooMany = fmt.Errorf("there are already %d targets: remove one first", MaxTargets)

func (p *Pusher) add(t Target) error {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	t.ID, t.Added = hex.EncodeToString(b), time.Now().UTC()
	return p.change(func(list []Target) ([]Target, error) {
		list = slices.DeleteFunc(list, func(o Target) bool { return o.Kind == t.Kind && o.URL == t.URL })
		if len(list) >= MaxTargets {
			return nil, ErrTooMany
		}
		return append(list, t), nil
	})
}

func (p *Pusher) AddWebPush(endpoint, p256dh, auth, origin string) error {
	u, err := config.CheckURL(endpoint)
	if err != nil || u.Scheme != "https" {
		return errors.New("a push subscription's endpoint must be an https URL")
	}
	if _, err := subscriber(p256dh, auth); err != nil {
		return err
	}
	return p.add(Target{Kind: WebPush, URL: endpoint, P256dh: p256dh, Auth: auth, Origin: origin})
}

func (p *Pusher) AddNtfy(topic, origin string) error {
	u, err := config.CheckURL(strings.TrimSpace(topic))
	if err != nil {
		return err
	}
	if strings.Trim(u.Path, "/") == "" {
		return fmt.Errorf("%s has no topic: give the topic's URL, such as https://ntfy.sh/my-topic", u.Host)
	}
	return p.add(Target{Kind: Ntfy, URL: u.String(), Origin: origin})
}

func (p *Pusher) Remove(id string) error {
	return p.change(func(list []Target) ([]Target, error) {
		return slices.DeleteFunc(list, func(t Target) bool { return t.ID == id }), nil
	})
}

func (p *Pusher) Send(ctx context.Context, m Message) Result {
	if p.Off {
		return Result{}
	}
	list, err := p.Targets()
	if err != nil {
		log.Printf("push: %v", err)
		return Result{Failed: 1}
	}
	m.Title, m.Body = line(m.Title), text(m.Body)
	var r Result
	var gone []string
	for _, t := range list {
		status, err := p.deliver(ctx, t, m)
		switch {
		case t.Kind == WebPush && (status == http.StatusNotFound || status == http.StatusGone):
			log.Printf("push: %s is gone (%d): dropped", t.Shown(), status)
			gone = append(gone, t.ID)
			r.Dropped++
		case err != nil:
			log.Printf("push: %s: %v", t.Shown(), err)
			r.Failed++
		default:
			r.Sent++
		}
	}
	if len(gone) > 0 {
		err := p.change(func(list []Target) ([]Target, error) {
			return slices.DeleteFunc(list, func(t Target) bool { return slices.Contains(gone, t.ID) }), nil
		})
		if err != nil {
			log.Printf("push: %v", err)
		}
	}
	return r
}

var ErrOff = errors.New("push is off on this relay (push: false in relay.yaml)")

var ErrNoTargets = errors.New("there's nowhere to send to: add a target first")

func (p *Pusher) Test(ctx context.Context) (Result, error) {
	if p.Off {
		return Result{}, ErrOff
	}
	if list, err := p.Targets(); err != nil || len(list) == 0 {
		return Result{}, cmp.Or(err, ErrNoTargets)
	}
	r := p.Send(ctx, Message{ID: NewID(time.Now()), Title: "Test notification", Body: "Notifications from autono-relay reach you here.", Path: "/notifications"})
	if r.Sent > 0 && r.Failed == 0 && r.Dropped == 0 && p.Heartbeat != "" {
		if err := p.ping(ctx); err != nil {
			log.Printf("push: heartbeat: %v", err)
		}
	}
	return r, nil
}

func (p *Pusher) ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Heartbeat, http.NoBody)
	if err != nil {
		return err
	}
	_, err = p.do(req)
	return err
}

func (p *Pusher) do(req *http.Request) (int, error) {
	req.Header.Set("User-Agent", "autono-relay")
	res, err := p.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	if res.StatusCode/100 != 2 {
		return res.StatusCode, fmt.Errorf("%s: %s", res.Status, line(string(answer)))
	}
	return res.StatusCode, nil
}

func (p *Pusher) deliver(ctx context.Context, t Target, m Message) (int, error) {
	var req *http.Request
	var err error
	switch t.Kind {
	case WebPush:
		req, err = p.webPush(ctx, t, m)
	case Ntfy:
		req, err = ntfy(ctx, t, m)
	default:
		err = fmt.Errorf("unknown kind %q", t.Kind)
	}
	if err != nil {
		return 0, err
	}
	return p.do(req)
}

func ntfy(ctx context.Context, t Target, m Message) (*http.Request, error) {
	body := m.Body
	if body == "" {
		body = m.Title
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, bytes.NewReader([]byte(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Title", header(m.Title))
	if t.Origin != "" && m.Path != "" {
		req.Header.Set("Click", t.Origin+m.Path)
	}
	req.Header.Set("Priority", "default")
	if m.Urgent {
		req.Header.Set("Priority", "high")
	}
	if len(m.Tags) > 0 {
		req.Header.Set("Tags", header(strings.Join(m.Tags, ",")))
	}
	return req, nil
}

func NewID(now time.Time) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b)
}

const maxBody = 1000

func header(s string) string {
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return mime.BEncoding.Encode("UTF-8", s)
}

func line(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

func text(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > maxBody {
		s = string(r[:maxBody-1]) + "…"
	}
	return s
}
