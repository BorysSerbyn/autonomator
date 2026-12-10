package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const loginTimeout = secretPageTimeout + 5*time.Minute

type loginStep struct {
	url, message, id string
	err              error
}

type pendingLogin struct {
	id      string
	session *sdk.ServerSession
	urlOK   bool
	steps   chan loginStep
	shown   chan bool
	cancel  context.CancelFunc
	mu      sync.Mutex
	said    []string
	prepare string
	unsent  []string
	notify  func(string)
	opened  []string
}

type loginRegistry struct {
	mu sync.Mutex
	m  map[string]*pendingLogin
}

func (r *loginRegistry) put(p *pendingLogin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[string]*pendingLogin{}
	}
	r.m[p.id] = p
}

func (r *loginRegistry) get(id string) *pendingLogin {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.m[id]
}

func (r *loginRegistry) remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.m, id)
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func clientShowsURLs(ss *sdk.ServerSession) bool {
	ip := ss.InitializeParams()
	if ip == nil || ip.Capabilities == nil || ip.Capabilities.Elicitation == nil {
		return false
	}
	return ip.Capabilities.Elicitation.URL != nil
}

func mcpLogin(ctx context.Context, s *autonomatorServer, req *sdk.CallToolRequest, t cliTool, args map[string]any) (*sdk.CallToolResult, error) {
	var p *pendingLogin
	if state := req.Params.RequestState; state != "" {
		if p = s.logins.get(state); p == nil {
			return nil, errors.New("that sign-in is no longer waiting (it finished or timed out); call auth_login again")
		}
		went := false
		for _, r := range req.Params.InputResponses {
			if er, ok := r.(*sdk.ElicitResult); ok && er.Action == "accept" {
				went = true
			}
		}
		p.setNotify(progressNotifier(ctx, req))
		select {
		case p.shown <- went:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		name, _ := args[t.args[0].prop].(string)
		if name == "" {
			return nil, fmt.Errorf("%s is required", t.args[0].prop)
		}
		if product.Server() {
			return nil, fmt.Errorf("a server's sign-ins can't reach a browser through this client: run `%s auth login %s` in the server's terminal", product.Command, name)
		}
		a, err := engine.Load(s.configPath, s.plugins, secretStore(s.configPath))
		if err != nil {
			return nil, err
		}
		kind, _ := args["kind"].(string)
		p = s.startLogin(a, name, kind, req.Session)
		p.setNotify(progressNotifier(ctx, req))
	}

	select {
	case st := <-p.steps:
		if st.url != "" {
			return &sdk.CallToolResult{
				InputRequests: sdk.InputRequestMap{st.id: &sdk.ElicitParams{
					Mode: "url", Message: st.message, URL: st.url, ElicitationID: st.id,
				}},
				RequestState: p.id,
			}, nil
		}
		s.logins.remove(p.id)
		p.complete()
		text := strings.Join(p.allSaid(), "\n")
		if st.err != nil {
			return toolText(strings.TrimSpace(text+"\n"+st.err.Error()), true), nil
		}
		return toolText(text, false), nil
	case <-ctx.Done():
		p.cancel()
		s.logins.remove(p.id)
		return nil, ctx.Err()
	}
}

func (s *autonomatorServer) startLogin(a *engine.App, name, kind string, ss *sdk.ServerSession) *pendingLogin {
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	p := &pendingLogin{
		id: randomID(), session: ss, urlOK: clientShowsURLs(ss),
		steps: make(chan loginStep, 1), shown: make(chan bool), cancel: cancel,
	}
	s.logins.put(p)
	go func() {
		defer cancel()
		defer s.logins.remove(p.id)
		err := a.SignIns().Login(ctx, name, kind, p)
		p.steps <- loginStep{err: err}
	}()
	return p
}

func progressNotifier(ctx context.Context, req *sdk.CallToolRequest) func(string) {
	token := req.Params.GetProgressToken()
	if token == nil {
		return nil
	}
	n := 0
	return func(msg string) {
		n++
		_ = req.Session.NotifyProgress(ctx, &sdk.ProgressNotificationParams{ProgressToken: token, Progress: float64(n), Message: msg})
	}
}

func (p *pendingLogin) setNotify(f func(string)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.notify = f
}

func (p *pendingLogin) Say(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	p.mu.Lock()
	p.said = append(p.said, msg)
	p.unsent = append(p.unsent, msg)
	notify := p.notify
	p.mu.Unlock()
	if notify != nil {
		notify(msg)
	}
}

func (p *pendingLogin) allSaid() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.said...)
}

func (p *pendingLogin) Prepare(_ context.Context, server, steps string) error {
	p.mu.Lock()
	p.prepare = steps
	p.mu.Unlock()
	p.Say("Before signing in to %s:\n%s", server, steps)
	return nil
}

func (p *pendingLogin) Secret(ctx context.Context, _, label string) (string, error) {
	p.mu.Lock()
	steps := p.prepare
	p.mu.Unlock()
	return secretPage(ctx, label, steps, func(url string) (func(), error) {
		return func() {}, p.present(ctx, url, "Enter "+label+" on this page; it goes straight to "+secrets.StoreName+".")
	})
}

func (p *pendingLogin) SignIn(ctx context.Context, server, url string) (string, error) {
	return "", p.present(ctx, url, "Sign in to "+server+" for "+product.Command+".")
}

func (p *pendingLogin) present(ctx context.Context, url, message string) error {
	p.mu.Lock()
	if len(p.unsent) > 0 {
		message = strings.Join(p.unsent, "\n") + "\n\n" + message
		p.unsent = nil
	}
	p.mu.Unlock()
	if !p.urlOK {
		if err := browser.Open(url); err != nil {
			return fmt.Errorf("this client can't show the page and no browser opened (%v); run `"+product.Command+" auth login` in a terminal", err)
		}
		p.Say("Opened a page in your browser: %s", message)
		return nil
	}
	id := randomID()
	select {
	case p.steps <- loginStep{url: url, message: message, id: id}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case went := <-p.shown:
		if !went {
			return errors.New("you didn't go on to the page")
		}
		p.mu.Lock()
		p.opened = append(p.opened, id)
		p.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *pendingLogin) complete() {
	p.mu.Lock()
	ids := p.opened
	p.opened = nil
	p.mu.Unlock()
	for _, id := range ids {
		_ = p.session.NotifyElicitationComplete(context.Background(), &sdk.ElicitationCompleteParams{ElicitationID: id})
	}
}
