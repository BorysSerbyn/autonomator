// Package web is the relay's HTTP server: its sign-in, and the rest behind it.
package web

import (
	"encoding/json"
	"log"
	"math"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

// CookieName is the session cookie's name.
const CookieName = "relay_session"

// Server serves the relay.
type Server struct {
	// Users is users.json, read on each sign-in.
	Users    string
	Sessions *auth.Sessions
	Backoff  *auth.Backoff
	Cores    *keeper.Keeper
	// Ping is how often events say the relay is there (15 seconds unless set).
	Ping   time.Duration
	events hub
}

// Handler is the server's routes: the app's files and the sign-in for
// anyone, the API only for a session.
func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/cores", s.cores)
	api.HandleFunc("GET /api/cores/{name}/routines", s.routines)
	api.HandleFunc("GET /api/cores/{name}/hooks", s.hooks)
	api.HandleFunc("GET /api/cores/{name}/runs", s.runs)
	api.HandleFunc("GET /api/cores/{name}/runs/{id...}", s.run)
	api.HandleFunc("GET /api/events", s.stream)
	api.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, problem{"no such API"})
	})

	mux := http.NewServeMux()
	mux.Handle("/api/", s.signedIn(api))
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, pwa.Files, "index.html") })
	files := http.FileServerFS(pwa.Files)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))
	return mux
}

// client is the address a request came from, and whether it came over HTTPS:
// a proxy on a loopback address is trusted to say both.
func client(r *http.Request) (addr string, https bool) {
	addr, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		addr = r.RemoteAddr
	}
	https = r.TLS != nil
	if ip := net.ParseIP(addr); ip == nil || !ip.IsLoopback() {
		return addr, https
	}
	if r.Header.Get("X-Forwarded-Proto") == "https" {
		https = true
	}
	if hops := strings.Split(r.Header.Get("X-Forwarded-For"), ","); net.ParseIP(strings.TrimSpace(hops[len(hops)-1])) != nil {
		addr = strings.TrimSpace(hops[len(hops)-1])
	}
	return addr, https
}

func setCookie(w http.ResponseWriter, r *http.Request, token string, life time.Duration) {
	_, https := client(r)
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/", MaxAge: int(life.Seconds()),
		HttpOnly: true, Secure: https, SameSite: http.SameSiteStrictMode})
}

func token(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type problem struct {
	Error string `json:"error"`
}

func (s *Server) signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, slid, ok := s.Sessions.Check(token(r))
		if !ok {
			writeJSON(w, http.StatusUnauthorized, problem{"sign in first"})
			return
		}
		if slid {
			setCookie(w, r, token(r), auth.SessionLife)
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type credentials struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func isJSON(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	addr, _ := client(r)
	if wait := s.Backoff.Wait(addr); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeJSON(w, http.StatusTooManyRequests, problem{"too many failed sign-ins: try again later"})
		return
	}
	var c credentials
	if !isJSON(r) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&c) != nil {
		writeJSON(w, http.StatusBadRequest, problem{"send the name and password as JSON"})
		return
	}
	users, _ := auth.LoadUsers(s.Users)
	u, ok := users.SignIn(c.Name, c.Password)
	if !ok {
		s.Backoff.Failed(addr)
		log.Printf("sign-in failed for %q from %s", c.Name, addr)
		writeJSON(w, http.StatusUnauthorized, problem{"wrong name or password"})
		return
	}
	s.Backoff.Succeeded(addr)
	t, err := s.Sessions.Start(u)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, problem{err.Error()})
		return
	}
	log.Printf("%s signed in from %s", u.Name, addr)
	setCookie(w, r, t, auth.SessionLife)
	writeJSON(w, http.StatusOK, struct {
		Name string `json:"name"`
	}{u.Name})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.Sessions.End(token(r))
	setCookie(w, r, "", -time.Second)
	w.WriteHeader(http.StatusNoContent)
}
