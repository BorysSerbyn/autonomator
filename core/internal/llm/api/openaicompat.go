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

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"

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
