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
	"sync"
	"sync/atomic"
	"time"

	"plataforma/internal/config"
	"plataforma/internal/store"
	"plataforma/internal/transcode"
	"plataforma/web"
)

type Server struct {
	cfg         config.Config
	store       *store.Store
	worker      *transcode.Worker
	log         *slog.Logger
	pages       map[string]*template.Template
	staticFS    fs.FS
	staticVer   string
	limiter     *limiter
	userLimiter *limiter
	segLimiter  *segLimiter
	tickets     *ticketStore
	pending     *pendingLogins
	susp        *suspicion
	photoMu     sync.Mutex // procesa las fotos de una en una (memoria)
	pushMu      sync.Mutex // claves VAPID y envío de avisos
	pushKeys    *vapidKeys
	pushClient  *http.Client

	// Ajustes editables desde el panel (se guardan en la base de datos).
	siteName atomic.Value // string
	contact  atomic.Value // string
	whatsapp atomic.Value // string: número del creador para renovar, solo dígitos

	// Asistente del primer arranque: activo mientras no exista ningún administrador.
	needsSetup atomic.Bool
	setupMu    sync.Mutex
}

const defaultSiteName = "Mi plataforma"

func New(cfg config.Config, st *store.Store, w *transcode.Worker, log *slog.Logger) (*Server, error) {
	s := &Server{cfg: cfg, store: st, worker: w, log: log, limiter: newLimiter(10, 15*time.Minute), userLimiter: newLimiter(30, 15*time.Minute),
		segLimiter: newSegLimiter(60, time.Second), tickets: newTicketStore(), susp: newSuspicion(), pending: newPendingLogins(),
		pushClient: &http.Client{Timeout: 15 * time.Second}}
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
	def := cfg.SiteName
	if def == "" {
		def = defaultSiteName
	}
	s.siteName.Store(st.GetSetting("site_name", def))
	s.contact.Store(st.GetSetting("contact", ""))
	s.whatsapp.Store(st.GetSetting("whatsapp", ""))
	n, err := st.CountAdmins()
	if err != nil {
		return nil, err
	}
	s.needsSetup.Store(n == 0)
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
	mux.HandleFunc("GET /manifest.webmanifest", s.handleManifest)
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	mux.HandleFunc("GET /push/key", s.requireUser(s.handlePushKey))
	mux.HandleFunc("POST /push/subscribe", s.requireUser(s.handlePushSubscribe))
	mux.HandleFunc("POST /push/unsubscribe", s.requireUser(s.handlePushUnsubscribe))
	mux.HandleFunc("GET /icon-192.png", s.iconHandler(192))
	mux.HandleFunc("GET /icon-512.png", s.iconHandler(512))
	mux.HandleFunc("GET /apple-touch-icon.png", s.iconHandler(180))

	// Primer arranque
	mux.HandleFunc("GET /setup", s.handleSetupPage)
	mux.HandleFunc("POST /setup", s.handleSetup)

	// Sesión
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("POST /logout", s.requireUser(s.handleLogout))
	mux.HandleFunc("POST /edad", s.handleAgeConfirm)
	mux.HandleFunc("GET /login/codigo", s.handleCodePage)
	mux.HandleFunc("POST /login/codigo", s.handleCode)
	mux.HandleFunc("GET /legal/{doc}", s.handleLegal)

	// Suscriptores (y administrador)
	mux.HandleFunc("GET /{$}", s.requireUser(s.handleGallery))
	mux.HandleFunc("GET /v/{id}", s.requireUser(s.handlePlayer))
	mux.HandleFunc("GET /media/{id}/{file...}", s.requireMedia(s.handleMedia))
	mux.HandleFunc("GET /key/{id}", s.requireMedia(s.handleKey))
	mux.HandleFunc("GET /thumb/{id}", s.requireMedia(s.handleThumb))
	mux.HandleFunc("GET /preview/{id}", s.requireMedia(s.handlePreview))
	mux.HandleFunc("GET /foto/{id}/{pid}", s.requireMedia(s.handlePhoto))
	mux.HandleFunc("POST /v/{id}/progreso", s.requireUser(s.handleProgress))
	mux.HandleFunc("POST /v/{id}/favorito", s.requireUser(s.handleFavorite))
	mux.HandleFunc("GET /foto/{id}/{pid}/{size}", s.requireMedia(s.handlePhoto))

	// Colaboradores
	mux.HandleFunc("GET /colaborador", s.requireCollab(s.handleCollabPanel))
	mux.HandleFunc("GET /colaborador/ventas.csv", s.requireCollab(s.handleCollabCSV))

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
	mux.HandleFunc("POST /admin/users/{id}/phone", s.requireAdmin(s.handleSetPhone))
	mux.HandleFunc("POST /admin/users/{id}/alert/clear", s.requireAdmin(s.handleClearAlert))
	mux.HandleFunc("POST /admin/users/{id}/purchases", s.requireAdmin(s.handleAddPurchase))
	mux.HandleFunc("POST /admin/users/{id}/purchases/remove", s.requireAdmin(s.handleRemovePurchase))
	mux.HandleFunc("POST /admin/videos", s.requireAdminUpload(s.handleUpload))
	mux.HandleFunc("GET /admin/videos/{id}", s.requireAdmin(s.handleEditVideoPage))
	mux.HandleFunc("POST /admin/videos/{id}", s.requireAdmin(s.handleEditVideo))
	mux.HandleFunc("POST /admin/videos/{id}/thumb", s.requireAdmin(s.handleThumbAt))
	mux.HandleFunc("POST /admin/videos/{id}/thumb/upload", s.requireAdminUpload(s.handleThumbUpload))
	mux.HandleFunc("POST /admin/albums", s.requireAdminUpload(s.handleCreateAlbum))
	mux.HandleFunc("POST /admin/videos/{id}/photos", s.requireAdminUpload(s.handleAddPhotos))
	mux.HandleFunc("POST /admin/photos/{pid}/delete", s.requireAdmin(s.handleDeletePhoto))
	mux.HandleFunc("POST /admin/photos/{pid}/cover", s.requireAdmin(s.handlePhotoCover))
	mux.HandleFunc("POST /admin/videos/{id}/retry", s.requireAdmin(s.handleRetryVideo))
	mux.HandleFunc("POST /admin/videos/{id}/delete", s.requireAdmin(s.handleDeleteVideo))
	mux.HandleFunc("POST /admin/videos/{id}/consents", s.requireAdminUpload(s.handleAddConsent))
	mux.HandleFunc("GET /admin/consents/{cid}", s.requireAdmin(s.handleGetConsent))
	mux.HandleFunc("POST /admin/consents/{cid}/delete", s.requireAdmin(s.handleDeleteConsent))
	mux.HandleFunc("GET /admin/api/videos", s.requireAdmin(s.handleVideoStatus))
	mux.HandleFunc("GET /admin/colaboradores", s.requireAdmin(s.handleCollaboratorsPage))
	mux.HandleFunc("POST /admin/colaboradores", s.requireAdmin(s.handleCreateCollaborator))
	mux.HandleFunc("POST /admin/colaboradores/opciones", s.requireAdmin(s.handleCollabOptions))
	mux.HandleFunc("POST /admin/users/{id}/payouts", s.requireAdmin(s.handleAddPayout))
	mux.HandleFunc("POST /admin/payouts/{pid}/delete", s.requireAdmin(s.handleDeletePayout))
	mux.HandleFunc("GET /admin/users/{id}/ventas.csv", s.requireAdmin(s.handleAdminCollabCSV))
	mux.HandleFunc("POST /admin/users/{id}/videos", s.requireAdmin(s.handleSetCollabVideos))
	mux.HandleFunc("GET /admin/cuenta", s.requireAdmin(s.handleAccountPage))
	mux.HandleFunc("POST /admin/cuenta/usuario", s.requireAdmin(s.handleAccountUsername))
	mux.HandleFunc("POST /admin/cuenta/clave", s.requireAdmin(s.handleAccountPassword))
	mux.HandleFunc("POST /admin/cuenta/sesiones", s.requireAdmin(s.handleAccountSessions))
	mux.HandleFunc("GET /admin/cuenta/2fa", s.requireAdmin(s.handleTOTPStart))
	mux.HandleFunc("POST /admin/cuenta/2fa", s.requireAdmin(s.handleTOTPStart))
	mux.HandleFunc("POST /admin/cuenta/2fa/activar", s.requireAdmin(s.handleTOTPEnable))
	mux.HandleFunc("POST /admin/cuenta/2fa/desactivar", s.requireAdmin(s.handleTOTPDisable))
	mux.HandleFunc("GET /admin/ingresos", s.requireAdmin(s.handleIncome))
	mux.HandleFunc("GET /admin/ingresos.csv", s.requireAdmin(s.handleIncomeCSV))
	mux.HandleFunc("POST /admin/ingresos", s.requireAdmin(s.handleAddPayment))
	mux.HandleFunc("POST /admin/ingresos/precios", s.requireAdmin(s.handlePrices))
	mux.HandleFunc("POST /admin/ingresos/{pid}/delete", s.requireAdmin(s.handleDeletePayment))
	mux.HandleFunc("GET /admin/actividad", s.requireAdmin(s.handleAuditPage))
	mux.HandleFunc("POST /admin/copias", s.requireAdmin(s.handleMakeBackup))
	mux.HandleFunc("GET /admin/copias/{name}", s.requireAdmin(s.handleDownloadBackup))
	mux.HandleFunc("POST /admin/videos/{id}/original/delete", s.requireAdmin(s.handleDeleteOriginal))
	mux.HandleFunc("POST /admin/originales/delete", s.requireAdmin(s.handleDeleteAllOriginals))
	mux.HandleFunc("GET /admin/ajustes", s.requireAdmin(s.handleSettingsPage))
	mux.HandleFunc("POST /admin/ajustes", s.requireAdmin(s.handleSettings))

	return s.securityHeaders(s.checkOrigin(s.setupGate(s.loadSession(mux))))
}

// RunCleanup borra sesiones caducadas periódicamente.
func (s *Server) RunCleanup(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.store.CleanupSessions(s.cfg.SessionTTL)
		s.limiter.cleanup()
		s.userLimiter.cleanup()
		s.segLimiter.cleanup()
		s.tickets.cleanup(s.store.Now())
		s.susp.cleanup(s.store.Now())
		s.pending.cleanup(s.store.Now())
		s.autoBackup()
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
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), display-capture=(), picture-in-picture=()")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if s.isHTTPS(r) {
			// Solo tienen efecto por HTTPS (por HTTP el navegador las ignora con avisos).
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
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
				// Se compara solo el dominio: algunos proxies (nginx con «Host $host»)
				// quitan el puerto al reenviar. Los formularios llevan además token CSRF.
				if !strings.EqualFold(hostOnly(o), hostOnly(r.Host)) {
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

// hostOnly quita el puerto de «dominio:puerto» (también con IPv6 entre corchetes).
func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return strings.Trim(h, "[]")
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

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// fromProxy indica si la petición llega a través de un proxy de confianza. En modo
// automático se confía en los que están en la misma máquina o en la red local
// (Nginx, Caddy, Traefik, Docker...), nunca en una IP pública.
func (s *Server) fromProxy(r *http.Request) bool {
	switch s.cfg.TrustProxy {
	case "true":
		return true
	case "false":
		return false
	}
	ip := net.ParseIP(remoteHost(r))
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// isHTTPS detecta si el visitante usa HTTPS, directamente o a través de un proxy.
func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return s.fromProxy(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// secureCookies: por defecto, cookies «Secure» solo cuando la web se usa por HTTPS,
// para que también funcione por HTTP en la red local (http://IP:9098).
func (s *Server) secureCookies(r *http.Request) bool {
	switch s.cfg.CookieSecure {
	case "true":
		return true
	case "false":
		return false
	}
	return s.isHTTPS(r)
}

func (s *Server) clientIP(r *http.Request) string {
	if s.fromProxy(r) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	return remoteHost(r)
}

func (s *Server) baseURL(r *http.Request) string {
	scheme := "http"
	if s.isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) site() string           { return s.siteName.Load().(string) }
func (s *Server) contactNote() string    { return s.contact.Load().(string) }
func (s *Server) whatsappNumber() string { return s.whatsapp.Load().(string) }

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
