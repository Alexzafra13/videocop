// Package server implementa la web: inicio de sesión, galería, reproductor y panel de administración.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"plataforma/internal/config"
	"plataforma/internal/store"
	"plataforma/internal/transcode"
	"plataforma/web"
)

type Server struct {
	cfg       config.Config
	store     *store.Store
	worker    *transcode.Worker
	log       *slog.Logger
	pages     map[string]*template.Template
	staticFS  fs.FS
	staticVer string
	limiter   *limiter
}

func New(cfg config.Config, st *store.Store, w *transcode.Worker, log *slog.Logger) (*Server, error) {
	s := &Server{cfg: cfg, store: st, worker: w, log: log, limiter: newLimiter(10, 15*time.Minute)}
	var err error
	s.staticFS, err = fs.Sub(web.FS, "static")
	if err != nil {
		return nil, err
	}
	s.staticVer, err = hashFS(s.staticFS)
	if err != nil {
		return nil, err
	}
	if err := s.loadTemplates(); err != nil {
		return nil, err
	}
	return s, nil
}

// Handler devuelve el manejador HTTP con todas las rutas.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("User-agent: *\nDisallow: /\n"))
	})
	mux.Handle("GET /static/", http.StripPrefix("/static/", s.staticHandler()))

	// Sesión
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("POST /logout", s.requireUser(s.handleLogout))

	// Suscriptores (y administrador)
	mux.HandleFunc("GET /{$}", s.requireUser(s.handleGallery))
	mux.HandleFunc("GET /v/{id}", s.requireUser(s.handlePlayer))
	mux.HandleFunc("GET /media/{id}/{file...}", s.requireMedia(s.handleMedia))
	mux.HandleFunc("GET /key/{id}", s.requireMedia(s.handleKey))
	mux.HandleFunc("GET /thumb/{id}", s.requireMedia(s.handleThumb))

	// Administración
	mux.HandleFunc("GET /admin", s.requireAdmin(s.handleAdmin))
	mux.HandleFunc("POST /admin/users", s.requireAdmin(s.handleCreateUser))
	mux.HandleFunc("POST /admin/users/{id}/extend", s.requireAdmin(s.handleExtendUser))
	mux.HandleFunc("POST /admin/users/{id}/expiry", s.requireAdmin(s.handleSetExpiry))
	mux.HandleFunc("POST /admin/users/{id}/disable", s.requireAdmin(s.handleDisableUser(true)))
	mux.HandleFunc("POST /admin/users/{id}/enable", s.requireAdmin(s.handleDisableUser(false)))
	mux.HandleFunc("POST /admin/users/{id}/password", s.requireAdmin(s.handleResetPassword))
	mux.HandleFunc("POST /admin/users/{id}/logout", s.requireAdmin(s.handleLogoutUser))
	mux.HandleFunc("POST /admin/users/{id}/delete", s.requireAdmin(s.handleDeleteUser))
	mux.HandleFunc("POST /admin/videos", s.requireAdminUpload(s.handleUpload))
	mux.HandleFunc("GET /admin/videos/{id}", s.requireAdmin(s.handleEditVideoPage))
	mux.HandleFunc("POST /admin/videos/{id}", s.requireAdmin(s.handleEditVideo))
	mux.HandleFunc("POST /admin/videos/{id}/retry", s.requireAdmin(s.handleRetryVideo))
	mux.HandleFunc("POST /admin/videos/{id}/delete", s.requireAdmin(s.handleDeleteVideo))
	mux.HandleFunc("GET /admin/api/videos", s.requireAdmin(s.handleVideoStatus))

	return s.securityHeaders(s.checkOrigin(s.loadSession(mux)))
}

// RunCleanup borra sesiones caducadas periódicamente.
func (s *Server) RunCleanup(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.store.CleanupSessions(s.cfg.SessionTTL)
		s.limiter.cleanup()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ---------- cabeceras de seguridad ----------

const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"media-src 'self' blob:; worker-src 'self' blob:; connect-src 'self'; font-src 'self'; " +
	"object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if s.cfg.CookieSecure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// checkOrigin rechaza peticiones que modifican datos si vienen de otra web.
func (s *Server) checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" {
				o := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
				if o != r.Host {
					http.Error(w, "Origen no permitido", http.StatusForbidden)
					return
				}
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(w, "Origen no permitido", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- estáticos ----------

func (s *Server) staticHandler() http.Handler {
	fsrv := http.FileServerFS(s.staticFS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") || r.URL.Path == "" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("v") == s.staticVer {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		fsrv.ServeHTTP(w, r)
	})
}

func hashFS(f fs.FS) (string, error) {
	h := sha256.New()
	var paths []string
	err := fs.WalkDir(f, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			paths = append(paths, p)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	for _, p := range paths {
		b, err := fs.ReadFile(f, p)
		if err != nil {
			return "", err
		}
		h.Write([]byte(p))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:10], nil
}

// ---------- utilidades ----------

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || s.cfg.CookieSecure {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("error interno", "path", r.URL.Path, "err", err)
	s.renderError(w, r, http.StatusInternalServerError, "Algo ha fallado. Inténtalo de nuevo en un momento.")
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.renderError(w, r, http.StatusNotFound, "Esta página no existe.")
}

func isNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }

func redirect(w http.ResponseWriter, r *http.Request, url string) {
	http.Redirect(w, r, url, http.StatusSeeOther)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
