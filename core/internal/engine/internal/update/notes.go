package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

type Notes struct {
	Tag, Body, URL string
	PublishedAt    *time.Time
}

const maxNotes = 1 << 20

func (s Source) Notes(ctx context.Context, tag string) (Notes, error) {
	if s.Repo == "" {
		return Notes{}, errors.New("this build doesn't know where its releases are")
	}
	if !semver.IsValid(tag) {
		return Notes{}, fmt.Errorf("%q isn't a release (vX.Y.Z)", tag)
	}
	api := strings.TrimSuffix(s.API, "/") + "/repos/" + s.Repo + "/releases/tags/" + url.PathEscape(tag)
	resp, err := s.get(ctx, api, "application/vnd.github+json")
	if notFound(err) {
		return Notes{}, fmt.Errorf("GitHub has no release %s", tag)
	}
	if err != nil {
		return Notes{}, fmt.Errorf("release %s's notes: %w", tag, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var rel struct {
		Tag         string     `json:"tag_name"`
		Body        string     `json:"body"`
		URL         string     `json:"html_url"`
		PublishedAt *time.Time `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxNotes)).Decode(&rel); err != nil {
		return Notes{}, fmt.Errorf("release %s's notes: %w", tag, err)
	}
	return Notes{Tag: tag, Body: strings.TrimSpace(rel.Body), URL: rel.URL, PublishedAt: rel.PublishedAt}, nil
}
