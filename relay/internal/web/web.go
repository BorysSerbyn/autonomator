// Package web is the relay's HTTP server: its sign-in, and the rest behind it.
package web

import (
	"log"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/update"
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
	// Updates says when a newer relay is released (none when nil).
	Updates *update.Checker
	// Ping is how often events say the relay is there (15 seconds unless set).
	Ping   time.Duration
	events hub
}

// Handler is the server's routes: the sign-in and the static files for
// anyone, the pages and the change stream only for a session. A POST from
// another site is refused.
func (s *Server) Handler() http.Handler {
	toSignIn := func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusSeeOther) }
	pages := http.NewServeMux()
	pages.HandleFunc("GET /{$}", s.cores)
	pages.HandleFunc("GET /cores/{name}", s.core)
	pages.HandleFunc("GET /cores/{name}/routines/{row}", s.runs(false))
	pages.HandleFunc("GET /cores/{name}/hooks/{row}", s.runs(true))
	pages.HandleFunc("GET /cores/{name}/runs/{id...}", s.run)
	pages.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { notFound(w, "page") })

	static := http.FileServerFS(pwa.Static)
	mux := http.NewServeMux()
	mux.Handle("/", s.signedIn(pages, toSignIn))
	mux.Handle("GET /events", s.signedIn(http.HandlerFunc(s.stream), func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "sign in first", http.StatusUnauthorized)
	}))
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, _ *http.Request) { signInPage(w, http.StatusOK, "", "") })
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
	mux.Handle("GET /static/", http.StripPrefix("/static", noCache(static)))
	mux.Handle("GET /sw.js", noCache(static))
	return http.NewCrossOriginProtection().Handler(mux)
}

func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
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

func (s *Server) signedIn(next http.Handler, refuse http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, slid, ok := s.Sessions.Check(token(r))
		if !ok {
			refuse(w, r)
			return
		}
		if slid {
			setCookie(w, r, token(r), auth.SessionLife)
		}
		next.ServeHTTP(w, r)
	})
}

func signInPage(w http.ResponseWriter, status int, name, problem string) {
	render(w, status, "signin", page{Title: "Sign In", SignIn: true, Name: name, Error: problem})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	addr, _ := client(r)
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	name, password := r.PostFormValue("name"), r.PostFormValue("password")
	if wait := s.Backoff.Wait(addr); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		signInPage(w, http.StatusTooManyRequests, name, "Too many failed sign-ins: try again later.")
		return
	}
	users, _ := auth.LoadUsers(s.Users)
	u, ok := users.SignIn(name, password)
	if !ok {
		s.Backoff.Failed(addr)
		log.Printf("sign-in failed for %q from %s", name, addr)
		signInPage(w, http.StatusUnauthorized, name, "Wrong name or password.")
		return
	}
	s.Backoff.Succeeded(addr)
	t, err := s.Sessions.Start(u)
	if err != nil {
		signInPage(w, http.StatusInternalServerError, name, err.Error())
		return
	}
	log.Printf("%s signed in from %s", u.Name, addr)
	setCookie(w, r, t, auth.SessionLife)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.Sessions.End(token(r))
	setCookie(w, r, "", -time.Second)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
