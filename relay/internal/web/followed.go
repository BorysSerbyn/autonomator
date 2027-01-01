package web

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type followedDrawn struct {
	*wire.RunStatusFollowed
	Hrefs map[string]string `json:"hrefs"`
}

func followedIn(core string, f *wire.RunStatusFollowed) *followedDrawn {
	d := &followedDrawn{RunStatusFollowed: f, Hrefs: map[string]string{}}
	for i := range f.Marks {
		m := &f.Marks[i]
		if m.Opens == nil {
			continue
		}
		if href := targetHref(core, *m.Opens); href != "" {
			d.Hrefs[m.Key] = href
		} else {
			m.Opens, m.Does = nil, ""
		}
	}
	return d
}

const roomCookie = "room"

type room struct{ width, height int }

func roomOf(width, height string) (is room, known bool) {
	is.width, _ = strconv.Atoi(width)
	is.height, _ = strconv.Atoi(height)
	return is, is.width > 0 && is.height > 0
}

func lastRoom(r *http.Request) room {
	if c, err := r.Cookie(roomCookie); err == nil {
		width, height, _ := strings.Cut(c.Value, "x")
		if is, known := roomOf(width, height); known {
			return is
		}
	}
	return room{390, 690}
}

func followedArgs(detail string, asked url.Values, is room) map[string]any {
	if detail == mainLoopDetail {
		return map[string]any{"detail": detail, "width": is.width, "height": is.height - mainLoopFoot}
	}
	args := map[string]any{"detail": detail, "width": is.width, "height": is.height}
	if of := asked.Get("of"); of != "" {
		args["graph"] = of
	}
	if change := asked.Get("change"); change != "" {
		args["change"] = change
	}
	if open := asked["open"]; len(open) > 0 {
		args["open"] = open
	}
	return args
}

func (s *Server) drawing(w http.ResponseWriter, r *http.Request) {
	detail, asked := r.PathValue("detail"), r.URL.Query()
	is, known := roomOf(asked.Get("width"), asked.Get("height"))
	if !slices.Contains(drawnForARoom, detail) {
		notFound(w, "drawing")
		return
	}
	if !known {
		http.Error(w, "say how wide and how high the room for it is", http.StatusBadRequest)
		return
	}
	var st wire.RunStatus
	code, err := s.ask(r, "status", followedArgs(detail, asked, is), &st)
	switch {
	case err != nil:
		http.Error(w, err.Error(), code)
	case st.Graph != nil && st.Graph.MainLoop != nil:
		answer(w, st.Graph.MainLoop)
	case st.Graph == nil || st.Graph.Followed == nil:
		http.Error(w, "there's nothing to draw", http.StatusBadGateway)
	default:
		answer(w, followedIn(r.PathValue("name"), st.Graph.Followed))
	}
}

func answer(w http.ResponseWriter, is any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(is)
}

type zipped struct {
	http.ResponseWriter
	to io.Writer
}

func (z zipped) Write(b []byte) (int, error) { return z.to.Write(b) }

func compressed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		to := gzip.NewWriter(w)
		defer func() { _ = to.Close() }()
		next(zipped{w, to}, r)
	}
}
