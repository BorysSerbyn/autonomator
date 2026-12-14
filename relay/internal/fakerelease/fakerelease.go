package fakerelease

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

const Platform = "linux-amd64"

type Release struct {
	*httptest.Server
	mu       sync.Mutex
	tag      string
	archive  []byte
	sums     string
	redirect string
	asked    map[string]int
}

func New(version string) *Release {
	r := &Release{asked: map[string]int{}}
	r.Publish(version)
	r.Server = httptest.NewTLSServer(http.HandlerFunc(r.serve))
	return r
}

func (r *Release) Releases() string { return r.URL + "/o/r" }

func (r *Release) Asset() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return asset(r.tag)
}

func asset(tag string) string {
	return "autono-relay-" + strings.TrimPrefix(tag, "v") + "-" + Platform + ".tar.gz"
}

func (r *Release) Publish(version string) {
	r.PublishArchive(version, Archive(version, Script(version)))
}

func (r *Release) PublishArchive(version string, archive []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tag, r.archive = "v"+version, archive
	r.sums = Sum(archive) + "  " + asset(r.tag) + "\n" + Sum([]byte("other")) + "  autonomator-" + version + "-linux-amd64.tar.gz\n"
}

func (r *Release) SetSums(sums string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sums = sums
}

func (r *Release) RedirectTo(url string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.redirect = url
}

func (r *Release) Downloads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked["archive"] + r.asked["sums"]
}

func Script(version string) []byte {
	return []byte("#!/bin/sh\necho " + version + "\n")
}

func Sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type File struct {
	Name, Link string
	Body       []byte
}

func Archive(version string, binary []byte) []byte {
	root := "autono-relay-" + version + "-" + Platform + "/"
	return Pack(File{Name: root + "share/autono-relay/LICENSE.md", Body: []byte("license")}, File{Name: root + "bin/autono-relay", Body: binary})
}

func Pack(files ...File) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		h := &tar.Header{Name: f.Name, Mode: 0o755, Size: int64(len(f.Body)), Typeflag: tar.TypeReg}
		if f.Link != "" {
			h = &tar.Header{Name: f.Name, Mode: 0o777, Linkname: f.Link, Typeflag: tar.TypeSymlink}
		}
		_ = tw.WriteHeader(h)
		_, _ = tw.Write(f.Body)
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func (r *Release) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	download := "/o/r/releases/download/" + r.tag + "/"
	switch req.URL.Path {
	case "/o/r/releases/latest":
		http.Redirect(w, req, "/o/r/releases/tag/"+r.tag, http.StatusFound)
	case download + "SHA256SUMS":
		r.asked["sums"]++
		_, _ = w.Write([]byte(r.sums))
	case download + asset(r.tag):
		target := "/assets/" + asset(r.tag)
		if r.redirect != "" {
			target = r.redirect
		}
		http.Redirect(w, req, target, http.StatusFound)
	case "/assets/" + asset(r.tag):
		r.asked["archive"]++
		_, _ = w.Write(r.archive)
	default:
		http.NotFound(w, req)
	}
}
