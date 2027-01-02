package web

import (
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/update"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

const CookieName = "relay_session"

type Server struct {
	Users    string
	Sessions *auth.Sessions
	Backoff  *auth.Backoff
	Cores    *keeper.Keeper
	Proxies  []netip.Prefix
	Updates  *update.Checker
	Push     *push.Pusher
	Ping     time.Duration
	events   hub
}

func (s *Server) Handler() http.Handler {
	toSignIn := func(w http.ResponseWriter, _ *http.Request) { signInPage(w, http.StatusUnauthorized, "", "") }
	pages := http.NewServeMux()
	pages.HandleFunc("GET /{$}", s.cores)
	pages.HandleFunc("GET /cores/{name}", s.core)
	for _, detail := range graphDetails {
		pages.HandleFunc("GET /cores/{name}/"+detail, compressed(s.graph(detail)))
	}
	pages.HandleFunc("GET /cores/{name}/drawing/{detail}", compressed(s.drawing))
	pages.HandleFunc("GET /cores/{name}/light", s.light)
	pages.HandleFunc("GET /cores/{name}/automations/{row}", s.runs())
	pages.HandleFunc("GET /cores/{name}/runs/{id...}", s.run)
	formerly := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/cores/"+url.PathEscape(r.PathValue("name"))+"/automations/"+url.PathEscape(r.PathValue("row")), http.StatusFound)
	}
	pages.HandleFunc("GET /cores/{name}/routines/{row}", formerly)
	pages.HandleFunc("GET /cores/{name}/hooks/{row}", formerly)
	s.notificationRoutes(pages)
	pages.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { notFound(w, "page") })

	files := http.FileServerFS(pwa.Static)
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	mux := http.NewServeMux()
	mux.Handle("/", s.signedIn(pages, toSignIn))
	mux.Handle("GET /events", s.signedIn(http.HandlerFunc(s.stream), func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "sign in first", http.StatusUnauthorized)
	}))
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, _ *http.Request) { signInPage(w, http.StatusOK, "", "") })
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
	mux.Handle("GET /static/", http.StripPrefix("/static", cached(static)))
	mux.Handle("GET /sw.js", cached(static))
	return http.NewCrossOriginProtection().Handler(mux)
}

func cached(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		if r.URL.Query().Has("v") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) client(r *http.Request) (addr string, https bool) {
	addr, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		addr = r.RemoteAddr
	}
	https = r.TLS != nil
	if !s.trusted(addr) {
		return addr, https
	}
	if r.Header.Get("X-Forwarded-Proto") == "https" {
		https = true
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(hops[i])
		if _, err := netip.ParseAddr(hop); err != nil {
			break
		}
		addr = hop
		if !s.trusted(hop) {
			break
		}
	}
	return addr, https
}

func (s *Server) trusted(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	proxies := s.Proxies
	if proxies == nil {
		proxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	}
	return slices.ContainsFunc(proxies, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, token string, life time.Duration) {
	_, https := s.client(r)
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
			s.setCookie(w, r, token(r), auth.SessionLife)
		}
		next.ServeHTTP(w, r)
	})
}

func signInPage(w http.ResponseWriter, status int, name, problem string) {
	render(w, status, "signin", page{Title: "Sign In", SignIn: true, Name: name, Error: problem})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	addr, _ := s.client(r)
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
	s.setCookie(w, r, t, auth.SessionLife)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.Sessions.End(token(r))
	s.setCookie(w, r, "", -time.Second)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
