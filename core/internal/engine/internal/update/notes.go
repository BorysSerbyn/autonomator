package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type Notes struct {
	Tag         string     `json:"tag"`
	Body        string     `json:"body"`
	URL         string     `json:"url,omitempty"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	FetchedAt   time.Time  `json:"fetchedAt"`
}

const NotesFresh = 24 * time.Hour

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

func CachedNotes(ctx context.Context, src Source, dir, tag string, now time.Time) (Notes, error) {
	path := filepath.Join(dir, filepath.Base(tag)+".json")
	var kept Notes
	b, err := os.ReadFile(path)
	haveKept := err == nil && json.Unmarshal(b, &kept) == nil && kept.Tag == tag
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Notes{}, err
	}
	if haveKept && now.Sub(kept.FetchedAt) < NotesFresh && !now.Before(kept.FetchedAt) {
		return kept, nil
	}
	n, err := src.Notes(ctx, tag)
	if err != nil {
		if haveKept {
			return kept, nil
		}
		return Notes{}, err
	}
	n.FetchedAt = now
	if err := os.MkdirAll(dir, 0o700); err == nil {
		_ = atomicfile.WriteJSON(path, n)
	}
	return n, nil
}
