package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"plataforma/internal/store"
)

// Verificación en dos pasos para el administrador (TOTP, RFC 6238): además de
// la contraseña, un código de 6 cifras de una app como Google Authenticator,
// Microsoft Authenticator o 1Password. Para recuperar el acceso sin el móvil hay
// 8 códigos de un solo uso y la orden «plataforma reset-admin USUARIO», que la
// desactiva.

const totpPeriod = 30

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b32.EncodeToString(b)
}

func totpCode(secret string, step int64) string {
	key, err := b32.DecodeString(strings.ToUpper(secret))
	if err != nil {
		return ""
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// totpMatch devuelve el intervalo del código si vale (se admite ±30 s de desfase).
func totpMatch(secret, code string, now time.Time) (int64, bool) {
	code = strings.NewReplacer(" ", "", "-", "").Replace(code)
	if len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / totpPeriod
	for _, d := range []int64{0, -1, 1} {
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, step+d)), []byte(code)) == 1 {
			return step + d, true
		}
	}
	return 0, false
}

func newRecoveryCodes() []string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	out := make([]string, 8)
	for i := range out {
		b := randomBytes(10)
		var sb strings.Builder
		for j, c := range b {
			if j == 5 {
				sb.WriteByte('-')
			}
			sb.WriteByte(alphabet[int(c)%len(alphabet)])
		}
		out[i] = sb.String()
	}
	return out
}

func (s *Server) otpauthURL(u *store.User, secret string) string {
	label := url.PathEscape(s.site() + ":" + u.Username)
	q := url.Values{"secret": {secret}, "issuer": {s.site()}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

func qrDataURL(text string) template.URL {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	c.Scale = 6
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(c.PNG()))
}

// ---------- segundo paso al entrar ----------

const pendingCookie = "p2"

type pendingLogin struct {
	userID   int64
	expires  time.Time
	attempts int
}

type pendingLogins struct {
	mu sync.Mutex
	m  map[string]*pendingLogin
}

func newPendingLogins() *pendingLogins { return &pendingLogins{m: map[string]*pendingLogin{}} }

func (p *pendingLogins) add(userID int64, now time.Time) string {
	tok := store.RandomToken(24)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.m[tok] = &pendingLogin{userID: userID, expires: now.Add(5 * time.Minute)}
	return tok
}

// get devuelve el usuario pendiente y cuenta el intento (máximo 5 por entrada).
func (p *pendingLogins) get(tok string, now time.Time) (int64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pl, ok := p.m[tok]
	if !ok || now.After(pl.expires) || pl.attempts >= 5 {
		delete(p.m, tok)
		return 0, false
	}
	pl.attempts++
	return pl.userID, true
}

func (p *pendingLogins) done(tok string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, tok)
}

func (p *pendingLogins) cleanup(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, v := range p.m {
		if now.After(v.expires) {
			delete(p.m, k)
		}
	}
}

// startSecondStep guarda la entrada a medias y pide el código.
func (s *Server) startSecondStep(w http.ResponseWriter, r *http.Request, u *store.User) {
	tok := s.pending.add(u.ID, s.store.Now())
	http.SetCookie(w, &http.Cookie{Name: pendingCookie, Value: tok, Path: "/login", MaxAge: 300,
		HttpOnly: true, Secure: s.secureCookies(r), SameSite: http.SameSiteStrictMode})
	redirect(w, r, "/login/codigo")
}

func (s *Server) handleCodePage(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(pendingCookie); err != nil {
		redirect(w, r, "/login")
		return
	}
	s.render(w, r, "login_code.html", http.StatusOK, nil)
}

func (s *Server) handleCode(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(pendingCookie)
	if err != nil {
		redirect(w, r, "/login")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow(ip) {
		s.render(w, r, "login_code.html", http.StatusTooManyRequests, map[string]any{"Error": "Demasiados intentos. Espera unos minutos."})
		return
	}
	now := s.store.Now()
	uid, ok := s.pending.get(c.Value, now)
	if !ok {
		s.render(w, r, "login.html", http.StatusUnauthorized, map[string]any{"Error": "Ha pasado demasiado tiempo o demasiados intentos. Vuelve a escribir tu usuario y contraseña."})
		return
	}
	u, err := s.store.GetUser(uid)
	if err != nil || !u.TOTPOn {
		s.pending.done(c.Value)
		redirect(w, r, "/login")
		return
	}
	code := strings.TrimSpace(r.PostFormValue("code"))
	valid := false
	if step, ok := totpMatch(u.TOTPSecret, code, now); ok {
		valid = s.store.UseTOTPStep(u.ID, step)
	} else if len(code) > 6 {
		valid = s.store.UseRecoveryCode(u.ID, code)
		if valid {
			s.log.Warn("entrada con código de recuperación", "usuario", u.Username, "quedan", s.store.RecoveryLeft(u.ID))
		}
	}
	if !valid {
		s.limiter.fail(ip)
		s.auditAs(r, u.Username, "acceso", "Código de verificación incorrecto")
		s.render(w, r, "login_code.html", http.StatusUnauthorized, map[string]any{"Error": "El código no es correcto o ya se ha usado. Escribe el que muestra ahora la app."})
		return
	}
	s.pending.done(c.Value)
	http.SetCookie(w, &http.Cookie{Name: pendingCookie, Value: "", Path: "/login", MaxAge: -1, HttpOnly: true, Secure: s.secureCookies(r)})
	token, err := s.store.CreateSession(u.ID, ip, r.UserAgent(), false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.setSessionCookie(w, r, token)
	s.auditAs(r, u.Username, "acceso", "Entró en el panel (con verificación en dos pasos)")
	redirect(w, r, "/admin")
}

// ---------- activar y desactivar desde Tu cuenta ----------

func (s *Server) handleTOTPStart(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetUser(sessionFrom(r).User.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if u.TOTPOn {
		redirect(w, r, "/admin/cuenta")
		return
	}
	secret := u.TOTPSecret
	if secret == "" || r.Method == http.MethodPost {
		secret = newTOTPSecret()
		if err := s.store.SetTOTPPending(u.ID, secret); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	s.renderTOTPSetup(w, r, u, secret, http.StatusOK, "")
}

func (s *Server) renderTOTPSetup(w http.ResponseWriter, r *http.Request, u *store.User, secret string, status int, problem string) {
	link := s.otpauthURL(u, secret)
	grouped := ""
	for i := 0; i < len(secret); i += 4 {
		end := min(i+4, len(secret))
		grouped += secret[i:end] + " "
	}
	s.render(w, r, "totp_setup.html", status, map[string]any{
		"QR": qrDataURL(link), "Link": template.URL(link), "Secret": strings.TrimSpace(grouped), "Error": problem,
	})
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetUser(sessionFrom(r).User.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if u.TOTPOn || u.TOTPSecret == "" {
		redirect(w, r, "/admin/cuenta")
		return
	}
	step, ok := totpMatch(u.TOTPSecret, r.PostFormValue("code"), s.store.Now())
	if !ok {
		s.renderTOTPSetup(w, r, u, u.TOTPSecret, http.StatusBadRequest, "El código no es correcto. Comprueba que la hora del móvil es automática y escribe el código que se ve ahora.")
		return
	}
	codes := newRecoveryCodes()
	if err := s.store.EnableTOTP(u.ID, step, codes); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.log.Info("verificación en dos pasos activada", "usuario", u.Username)
	s.audit(r, "ajustes", "Activó la verificación en dos pasos")
	s.render(w, r, "totp_codes.html", http.StatusOK, map[string]any{"Codes": codes})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	u := sessionFrom(r).User
	if _, err := s.store.Authenticate(u.Username, r.PostFormValue("current")); err != nil {
		s.renderAccount(w, r, http.StatusBadRequest, "La contraseña actual no es correcta.")
		return
	}
	if err := s.store.DisableTOTP(u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.log.Info("verificación en dos pasos desactivada", "usuario", u.Username)
	s.audit(r, "ajustes", "Desactivó la verificación en dos pasos")
	redirect(w, r, "/admin/cuenta?ok=2fa-off")
}
