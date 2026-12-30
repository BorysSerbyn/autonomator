package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

const modelsTimeout = 3 * time.Second

func (c OpenAICompat) Served(ctx context.Context, named ...string) (s llm.Served) {
	var err error
	if s.Models, err = c.models(ctx); err == nil {
		s.Listed = true
		s.Named = c.askedByName(ctx, s, s.Unasked(named))
		return s
	}
	if unlisted, answers := errors.AsType[*unlistedError](err); answers {
		s.Unlisted = unlisted.Error()
		return s
	}
	s.Problem = err.Error()
	if needs, says := errors.AsType[*NeedsKeyError](err); says {
		s.NeedsKey, s.KeyRefused = true, needs.Refused
	}
	_, s.Unreachable = errors.AsType[*noAnswerError](err)
	return s
}

type noAnswerError struct {
	baseURL, hint string
	timedOut      bool
}

func (e *noAnswerError) Error() string { return "nothing answers at " + e.baseURL + e.hint }

type unlistedError struct{ status int }

func (e *unlistedError) Error() string {
	switch e.status {
	case 0:
		return "it answers, but not in time to say which models it has"
	case http.StatusOK:
		return "it answers, but doesn't say which models it has"
	case http.StatusNotFound:
		return "it answers, but has no list of its models (HTTP 404 for /models): a URL usually ends in /v1"
	}
	return fmt.Sprintf("it answers, but doesn't say which models it has (HTTP %d)", e.status)
}

func (c OpenAICompat) get(ctx context.Context, name string) (status int, body []byte, err error) {
	for range 2 {
		status, body, err = c.getInTime(ctx, name)
		if slow, is := errors.AsType[*noAnswerError](err); !is || !slow.timedOut {
			break
		}
	}
	return status, body, err
}

func (c OpenAICompat) getInTime(ctx context.Context, name string) (status int, body []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	req, err := c.asksForModels(ctx, name)
	if err != nil {
		return 0, nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		defer func() { _ = resp.Body.Close() }()
		body, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	}
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	switch {
	case err != nil && connected.Load() && timedOut:
		return 0, nil, &unlistedError{}
	case err != nil:
		return 0, nil, &noAnswerError{c.BaseURL, c.hint(), timedOut}
	}
	return resp.StatusCode, body, nil
}

func (c OpenAICompat) asksForModels(ctx context.Context, name string) (*http.Request, error) {
	base, anthropic := strings.TrimSuffix(c.BaseURL, "/"), Protocol(c.BaseURL) == AnthropicProtocol
	if anthropic {
		base = strings.TrimSuffix(base, "/v1") + "/v1"
	}
	at := base + "/models"
	switch {
	case name != "":
		at += "/" + url.PathEscape(name)
	case anthropic:
		at += "?limit=1000"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	switch {
	case err != nil:
	case anthropic:
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("x-api-key", c.APIKey)
	case c.APIKey != "":
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	return req, err
}

func (c OpenAICompat) models(ctx context.Context) (models []llm.ServedModel, err error) {
	status, body, err := c.get(ctx, "")
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusUnauthorized:
		return nil, &NeedsKeyError{Connected: c.Connected, BaseURL: c.BaseURL, Status: status, Refused: c.APIKey != ""}
	case status/100 != 2:
		return nil, &unlistedError{status}
	}
	var list struct {
		Data []struct {
			ID        string `json:"id"`
			Line      any    `json:"line"`
			Created   any    `json:"created"`
			CreatedAt any    `json:"created_at"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &list) != nil || list.Data == nil {
		return nil, &unlistedError{http.StatusOK}
	}
	models = []llm.ServedModel{}
	for _, m := range list.Data {
		line, _ := m.Line.(string)
		models = append(models, llm.ServedModel{ID: m.ID, Family: line, Released: released(m.Created, m.CreatedAt)})
	}
	return models, nil
}

func (c OpenAICompat) askedByName(ctx context.Context, s llm.Served, names []string) map[string]llm.AskedByName {
	said := map[string]llm.AskedByName{}
	for _, name := range names {
		id, status := c.model(ctx, name)
		said[name] = llm.AskedByName{ID: id, Lacks: status == http.StatusNotFound && c.answersByName(ctx, s.IDs(), name)}
	}
	return said
}

func (c OpenAICompat) answersByName(ctx context.Context, listed []string, name string) bool {
	alike := slices.IndexFunc(listed, func(id string) bool { return strings.Contains(id, "/") == strings.Contains(name, "/") })
	if alike < 0 {
		return len(listed) == 0
	}
	_, status := c.model(ctx, listed[alike])
	return status == http.StatusOK
}

func (c OpenAICompat) model(ctx context.Context, name string) (id string, status int) {
	status, body, _ := c.get(ctx, name)
	if status != http.StatusOK {
		return "", status
	}
	is := struct {
		ID string `json:"id"`
	}{}
	if json.Unmarshal(body, &is) != nil || is.ID == "" {
		return "", 0
	}
	return is.ID, status
}

func released(created, createdAt any) time.Time {
	if seconds, is := created.(float64); is && seconds > 0 {
		return time.Unix(int64(seconds), 0).UTC()
	}
	text, _ := createdAt.(string)
	at, _ := time.Parse(time.RFC3339, text)
	return at
}
