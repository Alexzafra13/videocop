package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"sync"
	"time"

	"plataforma/internal/store"
)

const cookieName = "sid"

type ctxKey int

const (
	ctxSession ctxKey = iota
	ctxStaleCookie
)

func sessionFrom(r *http.Request) *store.Session {
	s, _ := r.Context().Value(ctxSession).(*store.Session)
	return s
}

// loadSession lee la cookie y añade la sesión (si es válida) al contexto.
func (s *Server) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		c, err := r.Cookie(cookieName)
		if err == nil && c.Value != "" {
			sess, err := s.store.GetSession(c.Value, s.cfg.SessionTTL)
			ctx := r.Context()
			if err == nil {
				ctx = context.WithValue(ctx, ctxSession, sess)
			} else {
				if !isNotFound(err) {
					s.log.Error("leyendo sesión", "err", err)
				}
				ctx = context.WithValue(ctx, ctxStaleCookie, true)
			}
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(s.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   s.secureCookies(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secureCookies(r), SameSite: http.SameSiteLaxMode,
	})
}

// requireUser exige una sesión con acceso vigente. En los POST valida también el token CSRF.
func (s *Server) requireUser(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := sessionFrom(r)
		if sess == nil {
			s.clearSessionCookie(w, r)
			if r.Context().Value(ctxStaleCookie) != nil {
				redirect(w, r, "/login?cerrada=1")
			} else {
				redirect(w, r, "/login")
			}
			return
		}
		if !sess.User.HasAccess(s.store.Now()) {
			s.store.DeleteSession(sess.TokenHash)
			s.clearSessionCookie(w, r)
			redirect(w, r, "/login?caducada=1")
			return
		}
		// Renueva la caducidad de la cookie mientras se usa la web (la sesión dura
		// SESSION_DAYS desde la última visita, no desde el inicio de sesión).
		if r.Method == http.MethodGet {
			if c, err := r.Cookie(cookieName); err == nil && time.Since(sess.LastSeen) > time.Hour {
				s.setSessionCookie(w, r, c.Value)
			}
		}
		if r.Method == http.MethodPost && !validCSRF(sess, r.PostFormValue("csrf")) {
			s.renderError(w, r, http.StatusForbidden, "La página ha caducado. Vuelve atrás, recárgala e inténtalo de nuevo.")
			return
		}
		h(w, r)
	}
}

func (s *Server) requireAdmin(h http.HandlerFunc) http.HandlerFunc {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		if !sessionFrom(r).User.IsAdmin {
			s.notFound(w, r)
			return
		}
		h(w, r)
	})
}

// requireAdminUpload es como requireAdmin, pero el CSRF lo valida el propio
// manejador de subida (el cuerpo es multipart y se lee en streaming).
func (s *Server) requireAdminUpload(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := sessionFrom(r)
		if sess == nil || !sess.User.IsAdmin {
			http.Error(w, "No autorizado", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

// requireMedia protege vídeo, claves y miniaturas: responde 403 en vez de redirigir.
func (s *Server) requireMedia(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := sessionFrom(r)
		if sess == nil || !sess.User.HasAccess(s.store.Now()) {
			http.Error(w, "No autorizado", http.StatusForbidden)
			return
		}
		// Bloquea el uso desde otras webs (hotlinking) y las peticiones que no salen
		// de ninguna página («none»: extensiones del navegador, dirección pegada…).
		if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "none" {
			http.Error(w, "No autorizado", http.StatusForbidden)
			return
		}
		// Solo se sirven al reproductor y a la galería, no abiertos como página.
		if navigatedDirectly(r) {
			http.Error(w, "No disponible", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func validCSRF(sess *store.Session, got string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(sess.CSRF)) == 1
}

// ---------- inicio y cierre de sesión ----------

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if sess := sessionFrom(r); sess != nil && sess.User.HasAccess(s.store.Now()) {
		redirect(w, r, "/")
		return
	}
	if !s.ageConfirmed(r) {
		s.render(w, r, "age.html", http.StatusOK, nil)
		return
	}
	s.rememberAge(w, r)
	data := map[string]any{}
	q := r.URL.Query()
	switch {
	case q.Has("caducada"):
		data["Notice"] = "Tu suscripción ha finalizado. Renuévala para volver a acceder."
	case q.Has("cerrada"):
		data["Notice"] = "Tu sesión se ha cerrado porque se ha iniciado en otro dispositivo. Solo se permite una sesión activa por cuenta."
	}
	s.render(w, r, "login.html", http.StatusOK, data)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	userKey := "u:" + strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
	// Límite por IP y, más alto, por usuario (por si alguien prueba desde muchas IP).
	if !s.limiter.allow(ip) || !s.userLimiter.allow(userKey) {
		s.render(w, r, "login.html", http.StatusTooManyRequests, map[string]any{
			"Error": "Demasiados intentos. Espera unos minutos antes de volver a intentarlo.",
		})
		return
	}
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	fail := func(msg string) {
		s.render(w, r, "login.html", http.StatusUnauthorized, map[string]any{"Error": msg, "Username": username})
	}
	if username == "" || password == "" || len(username) > 64 || len(password) > 200 {
		fail("Usuario o contraseña incorrectos.")
		return
	}
	u, err := s.store.Authenticate(username, password)
	if err != nil {
		if !isNotFound(err) {
			s.serverError(w, r, err)
			return
		}
		s.limiter.fail(ip)
		s.userLimiter.fail(userKey)
		if a, err := s.store.GetUserByUsername(username); err == nil && a.IsAdmin {
			s.auditAs(r, a.Username, "acceso", "Contraseña incorrecta al entrar")
		}
		fail("Usuario o contraseña incorrectos.")
		return
	}
	s.limiter.reset(ip)
	s.userLimiter.reset(userKey)
	if !u.IsAdmin && u.Disabled {
		fail("Esta cuenta no está activa.")
		return
	}
	if u.IsAdmin && u.TOTPOn {
		s.startSecondStep(w, r, u)
		return
	}
	if s.checkSharing(r, u, ip) {
		fail("Esta cuenta se ha desactivado porque se ha usado desde demasiados sitios a la vez. Escríbenos para reactivarla.")
		return
	}
	// Los suscriptores solo pueden tener una sesión abierta; el administrador, varias.
	token, err := s.store.CreateSession(u.ID, ip, r.UserAgent(), !u.IsAdmin)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.setSessionCookie(w, r, token)
	s.rememberAge(w, r)
	switch {
	case u.IsAdmin:
		s.auditAs(r, u.Username, "acceso", "Entró en el panel")
		redirect(w, r, "/admin")
	case u.IsCollab():
		redirect(w, r, "/colaborador")
	default:
		redirect(w, r, "/")
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.store.DeleteSession(sessionFrom(r).TokenHash)
	s.clearSessionCookie(w, r)
	redirect(w, r, "/login")
}

// ---------- límite de intentos de inicio de sesión ----------

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	m      map[string]*attempts
}

type attempts struct {
	n     int
	reset time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, m: map[string]*attempts{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.m[key]
	if !ok || time.Now().After(a.reset) {
		return true
	}
	return a.n < l.max
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.m[key]
	if !ok || time.Now().After(a.reset) {
		a = &attempts{reset: time.Now().Add(l.window)}
		l.m[key] = a
	}
	a.n++
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

func (l *limiter) cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for k, a := range l.m {
		if now.After(a.reset) {
			delete(l.m, k)
		}
	}
}
