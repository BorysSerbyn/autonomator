package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type OpenAICompat struct {
	Connected       string
	BaseURL, APIKey string
	KeepAlive       string
	ReasoningEffort string
}

type fieldsAdded struct {
	OpenAICompat
	keepAliveRefused atomic.Bool
}

func (c OpenAICompat) requestOptions() []option.RequestOption {
	if c.KeepAlive == "" && c.ReasoningEffort == "" {
		return nil
	}
	return []option.RequestOption{option.WithMiddleware((&fieldsAdded{OpenAICompat: c}).toRequest)}
}

func (c *fieldsAdded) toRequest(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	if !strings.HasSuffix(req.URL.Path, "/chat/completions") || req.Body == nil {
		return next(req)
	}
	keepAlive := c.KeepAlive != "" && !c.keepAliveRefused.Load()
	if !keepAlive && c.ReasoningEffort == "" {
		return next(req)
	}
	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return next(withBody(req, body))
	}
	if c.ReasoningEffort != "" {
		fields["reasoning_effort"], _ = json.Marshal(c.ReasoningEffort)
	}
	without, err := json.Marshal(fields)
	if err != nil {
		return next(withBody(req, body))
	}
	if !keepAlive {
		return next(withBody(req, without))
	}
	fields["keep_alive"], _ = json.Marshal(c.KeepAlive)
	with, err := json.Marshal(fields)
	if err != nil {
		return next(withBody(req, without))
	}
	resp, err := next(withBody(req, with))
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		return resp, err
	}
	answer, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !refusesKeepAlive(answer) {
		resp.Body = io.NopCloser(bytes.NewReader(answer))
		return resp, nil
	}
	resp, err = next(withBody(req, without))
	c.keepAliveRefused.Store(err == nil && resp.StatusCode != http.StatusBadRequest)
	return resp, err
}

func refusesKeepAlive(body []byte) bool {
	s := strings.ToLower(string(body))
	for _, phrase := range []string{"keep_alive", "unrecognized request argument", "unknown field", "unknown parameter", "extra fields not permitted", "extra inputs are not permitted"} {
		if strings.Contains(s, phrase) {
			return true
		}
	}
	return false
}

func withBody(req *http.Request, body []byte) *http.Request {
	r := req.Clone(req.Context())
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	r.ContentLength = int64(len(body))
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return r
}

func (c OpenAICompat) Host() string {
	if u, err := url.Parse(c.BaseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return c.BaseURL
}

func (c OpenAICompat) CheckURL() error {
	if c.BaseURL == "" {
		return errors.New("its URL isn't set")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("its URL %q isn't an http(s) URL", c.BaseURL)
	}
	return nil
}

const ModelsTimeout = 3 * time.Second

type NeedsKeyError struct {
	Connected, BaseURL string
	Status             int
	Refused            bool
}

func (e *NeedsKeyError) Error() string {
	if e.Refused {
		return fmt.Sprintf("the server at %s refuses its API key (HTTP %d): `%s auth login %s` with another", e.BaseURL, e.Status, product.Command, e.Connected)
	}
	return fmt.Sprintf("the server at %s needs an API key (HTTP %d): `%s auth login %s`", e.BaseURL, e.Status, product.Command, e.Connected)
}

type NoAnswerError struct{ BaseURL, Hint string }

func (e *NoAnswerError) Error() string { return "nothing answers at " + e.BaseURL + e.Hint }

func (c OpenAICompat) asksForModels(ctx context.Context) (*http.Request, error) {
	base, anthropic := strings.TrimSuffix(c.BaseURL, "/"), Protocol(c.BaseURL) == AnthropicProtocol
	path := "/models"
	if anthropic {
		base, path = strings.TrimSuffix(base, "/v1"), "/v1/models?limit=1000"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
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

func (c OpenAICompat) Models(ctx context.Context) (models []llm.ServedModel, ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, ModelsTimeout)
	defer cancel()
	req, err := c.asksForModels(ctx)
	if err != nil {
		return nil, false, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false, &NoAnswerError{c.BaseURL, c.hint()}
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, false, &NeedsKeyError{Connected: c.Connected, BaseURL: c.BaseURL, Status: resp.StatusCode, Refused: c.APIKey != ""}
	case resp.StatusCode == http.StatusNotFound:
		return nil, false, fmt.Errorf("the server at %s has no OpenAI-compatible API there (HTTP 404 for /models): check %s (it usually ends in /v1)", c.BaseURL, Setting(c.Connected, URLField))
	case resp.StatusCode/100 != 2:
		return nil, false, fmt.Errorf("the server at %s answered with an error (HTTP %d)", c.BaseURL, resp.StatusCode)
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
		return nil, false, nil
	}
	models = []llm.ServedModel{}
	for _, m := range list.Data {
		line, _ := m.Line.(string)
		models = append(models, llm.ServedModel{ID: m.ID, Family: line, Released: released(m.Created, m.CreatedAt)})
	}
	return models, true, nil
}

func released(created, createdAt any) time.Time {
	if seconds, is := created.(float64); is && seconds > 0 {
		return time.Unix(int64(seconds), 0).UTC()
	}
	text, _ := createdAt.(string)
	at, _ := time.Parse(time.RFC3339, text)
	return at
}

func (c OpenAICompat) plainError(err error) error {
	var apiErr *openai.Error
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.As(err, &apiErr):
		msg := strings.TrimSpace(apiErr.Message)
		if msg == "" {
			msg = strings.TrimSpace(apiErr.RawJSON())
		}
		if msg == "" {
			msg = "no details"
		}
		return fmt.Errorf("the server at %s answered with an error (HTTP %d): %s", c.BaseURL, apiErr.StatusCode, msg)
	case errors.As(err, &netErr):
		return fmt.Errorf("the server at %s isn't answering%s: %w", c.BaseURL, c.hint(), err)
	}
	return err
}

func (c OpenAICompat) hint() string {
	var servers []string
	for _, k := range KnownAPIs {
		if k.Is(Connection{URL: c.BaseURL}) {
			servers = append(servers, k.Server)
		}
	}
	if len(servers) == 0 {
		return ""
	}
	return " (is " + strings.Join(servers, " or ") + " running?)"
}
