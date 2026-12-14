package web

import (
	"fmt"
	"log"
	"net/http"

	"github.com/BorysSerbyn/autonomator/relay/internal/push"
)

func (s *Server) notificationRoutes(pages *http.ServeMux) {
	if s.Push == nil {
		return
	}
	pages.HandleFunc("GET /notifications", func(w http.ResponseWriter, _ *http.Request) { s.notifications(w, http.StatusOK, "", "") })
	pages.HandleFunc("POST /notifications/web-push", s.form(func(r *http.Request) error {
		return s.Push.AddWebPush(r.PostFormValue("endpoint"), r.PostFormValue("p256dh"), r.PostFormValue("auth"), s.origin(r))
	}))
	pages.HandleFunc("POST /notifications/ntfy", s.form(func(r *http.Request) error {
		return s.Push.AddNtfy(r.PostFormValue("url"), s.origin(r))
	}))
	pages.HandleFunc("POST /notifications/targets/{id}/remove", s.form(func(r *http.Request) error {
		return s.Push.Remove(r.PathValue("id"))
	}))
	pages.HandleFunc("POST /notifications/test", func(w http.ResponseWriter, r *http.Request) {
		res, err := s.Push.Test(r.Context())
		switch {
		case err != nil:
			s.notifications(w, http.StatusOK, "", err.Error())
		case res.Failed > 0 || res.Dropped > 0:
			s.notifications(w, http.StatusOK, "", fmt.Sprintf("Sent to %d, failed for %d, and %d no longer subscribed were removed: the relay's log says why.", res.Sent, res.Failed, res.Dropped))
		default:
			s.notifications(w, http.StatusOK, fmt.Sprintf("Sent to %d.", res.Sent), "")
		}
	})
}

func (s *Server) origin(r *http.Request) string {
	if _, https := s.client(r); https {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func (s *Server) form(change func(*http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := change(r); err != nil {
			log.Printf("notifications: %v", err)
			s.notifications(w, http.StatusBadRequest, "", err.Error())
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/notifications", http.StatusSeeOther)
	}
}

func (s *Server) notifications(w http.ResponseWriter, status int, said, problem string) {
	list, err := s.Push.Targets()
	if err != nil && problem == "" {
		problem = err.Error()
	}
	render(w, status, "notifications", page{Title: "Notifications", Back: &link{"/", "Cores"}, Error: problem, Said: said,
		Push: pushView{Targets: list, Key: s.Push.PublicKey(), Off: s.Push.Off}})
}

type pushView struct {
	Targets []push.Target
	Key     string
	Off     bool
}
