// Package web is the browser interface: server-rendered pages and plain
// HTML forms over the store and the advisor.
package web

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/aliforever/skillpath/internal/advisor"
	"github.com/aliforever/skillpath/internal/learning"
	"github.com/aliforever/skillpath/internal/store"
)

//go:embed templates/*.html static/*
var assets embed.FS

// maxBody bounds a submitted form. The largest form is the skill list.
const maxBody = 256 << 10

// Server serves the web interface.
type Server struct {
	store   *store.Store
	lib     *learning.Library
	advisor *advisor.Service
	log     *slog.Logger
	pending *pendingAdvice

	indexPage   *template.Template
	profilePage *template.Template
}

// New returns a Server. The templates are parsed here, so a broken
// template stops startup instead of the first request.
func New(st *store.Store, lib *learning.Library, adv *advisor.Service, log *slog.Logger) (*Server, error) {
	s := &Server{store: st, lib: lib, advisor: adv, log: log, pending: newPendingAdvice(time.Now)}
	var err error
	if s.indexPage, err = template.ParseFS(assets, "templates/layout.html", "templates/index.html"); err != nil {
		return nil, fmt.Errorf("parse index page: %w", err)
	}
	if s.profilePage, err = template.ParseFS(assets, "templates/layout.html", "templates/profile.html"); err != nil {
		return nil, fmt.Errorf("parse profile page: %w", err)
	}
	return s, nil
}

// Handler returns the routes behind the checks every request gets.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /{$}", s.handle(s.index))
	mux.Handle("POST /profiles", s.handle(s.createProfile))
	mux.Handle("POST /demo", s.handle(s.createDemo))
	mux.Handle("GET /profiles/{id}", s.handle(s.showProfile))
	mux.Handle("POST /profiles/{id}/profile", s.handle(s.saveProfile))
	mux.Handle("POST /profiles/{id}/goal", s.handle(s.saveGoal))
	mux.Handle("POST /profiles/{id}/complete", s.handle(s.completeStep))
	mux.Handle("POST /profiles/{id}/reopen", s.handle(s.reopenStep))
	mux.Handle("POST /profiles/{id}/advice", s.handle(s.askAdvice))
	mux.Handle("POST /profiles/{id}/advice/apply", s.handle(s.applyAdvice))

	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err) // the directory is embedded, so this cannot fail at run time
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))

	// Forms are the only way to change anything, so refusing cross-origin
	// form posts is the whole CSRF defence a loopback service needs.
	return s.logRequests(http.NewCrossOriginProtection().Handler(limitBody(mux)))
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// statusWriter remembers the status code for the request log.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		s.log.InfoContext(r.Context(), "request", "method", r.Method, "path", r.URL.Path, "status", sw.status, "elapsed", time.Since(start))
	})
}

// handle adapts a handler that returns an error. Handlers write a
// response only on success; every failure is turned into a response here.
func (s *Server) handle(fn func(http.ResponseWriter, *http.Request) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The form is read here, before any handler acts, so that an
		// oversized or malformed body is refused even by an action
		// that takes no fields.
		if r.Method == http.MethodPost {
			// ParseForm leaves any other kind of body unread, which
			// would let it through unchecked.
			if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); r.ContentLength != 0 && kind != "application/x-www-form-urlencoded" {
				s.fail(w, r, fmt.Errorf("%w: content type %q", errBadForm, kind))
				return
			}
			if err := r.ParseForm(); err != nil {
				s.fail(w, r, fmt.Errorf("%w: %w", errBadForm, err))
				return
			}
		}
		if err := fn(w, r); err != nil {
			s.fail(w, r, err)
		}
	})
}

// errBadForm reports a request body that could not be read as a form.
var errBadForm = errors.New("unreadable form")

// errExpired reports an advisor suggestion that can no longer be applied.
var errExpired = errors.New("suggestion expired")

// fail answers a request that could not be carried out. When the request
// concerns a profile, the learner gets the profile page in its current
// state with an explanation, not a bare error.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // the browser has gone; nobody is waiting for an answer
	}
	status, message := describe(err)
	if status >= http.StatusInternalServerError {
		s.log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "err", err)
	}
	if id, idErr := profileID(r); idErr == nil && status != http.StatusNotFound {
		if snap, loadErr := s.store.Load(r.Context(), id); loadErr == nil {
			s.renderProfile(w, r, status, snap, pageOptions{flash: message, flashIsError: true})
			return
		}
	}
	http.Error(w, message, status)
}

// describe chooses the status code and the words for a failure.
func describe(err error) (int, string) {
	var (
		fieldErr *store.FieldError
		tooLarge *http.MaxBytesError
	)
	switch {
	case errors.As(err, &fieldErr):
		return http.StatusBadRequest, "Not saved: " + fieldErr.Error() + "."
	case errors.Is(err, learning.ErrUnknownSkill), errors.Is(err, learning.ErrInvalidLevel), errors.Is(err, learning.ErrDuplicateSkill):
		return http.StatusBadRequest, "Not saved: the form named a skill or level that does not exist."
	case errors.As(err, &tooLarge):
		return http.StatusRequestEntityTooLarge, "Not saved: the form was too large."
	case errors.Is(err, errBadForm):
		return http.StatusBadRequest, "Not saved: the form could not be read."
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound, "There is no such profile."
	case errors.Is(err, store.ErrConflict):
		return http.StatusConflict, "This page was out of date, so nothing was changed. The current state is shown below."
	case errors.Is(err, store.ErrNotReady):
		return http.StatusConflict, "That step is not ready any more, so nothing was changed. The current path is shown below."
	case errors.Is(err, errExpired):
		return http.StatusConflict, "That suggestion has expired. Ask the advisor again."
	default:
		return http.StatusInternalServerError, "Something went wrong on the server. Nothing was changed."
	}
}

// render executes a template into a buffer first, so a failure half-way
// never sends a broken page.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, tmpl *template.Template, data any) {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		s.log.ErrorContext(r.Context(), "render failed", "path", r.URL.Path, "err", err)
		http.Error(w, "Something went wrong on the server.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if _, err := buf.WriteTo(w); err != nil {
		s.log.DebugContext(r.Context(), "write response", "err", err)
	}
}

func profileID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("profile %q: %w", r.PathValue("id"), store.ErrNotFound)
	}
	return id, nil
}
