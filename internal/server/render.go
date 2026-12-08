package server

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"plataforma/web"
)

// Pestaña del panel resaltada en cada página.
var adminTabs = map[string]string{
	"admin.html": "cuentas", "credentials.html": "cuentas",
	"video_edit.html": "videos", "settings.html": "ajustes",
	"collaborators.html": "colaboradores", "account.html": "cuenta",
	"income.html":     "ingresos",
	"audit.html":      "ajustes",
	"totp_setup.html": "cuenta", "totp_codes.html": "cuenta",
}

var meses = [...]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

func (s *Server) loadTemplates() error {
	funcs := template.FuncMap{
		"fecha":       s.fecha,
		"fechaHora":   s.fechaHora,
		"fechaISO":    s.fechaISO,
		"duracion":    duracion,
		"precio":      precio,
		"euros":       euros,
		"tamano":      tamano,
		"add":         func(a, b int) int { return a + b },
		"precioNum":   func(c int) string { return strings.TrimSuffix(precio(c), " €") },
		"reloj":       duracion,
		"previewLens": func() []float64 { return []float64{0, 5, 8, 10, 15, 20, 30} },
		"hace":        s.hace,
		"static":      func(p string) string { return "/static/" + p + "?v=" + s.staticVer },
		"nuevo":       func(t time.Time) bool { return s.store.Now().Sub(t) < 7*24*time.Hour },
		"inicial": func(name string) string {
			for _, r := range name {
				return strings.ToUpper(string(r))
			}
			return "?"
		},
		"telefono": prettyPhone,
	}
	pages, err := fs.Glob(web.FS, "templates/*.html")
	if err != nil {
		return err
	}
	s.pages = map[string]*template.Template{}
	for _, p := range pages {
		name := path.Base(p)
		if name == "base.html" {
			continue
		}
		t, err := template.New(name).Funcs(funcs).ParseFS(web.FS, "templates/base.html", p)
		if err != nil {
			return fmt.Errorf("plantilla %s: %w", name, err)
		}
		s.pages[name] = t
	}
	return nil
}

// render pinta una página con los datos comunes (sesión, CSRF, nombre del sitio).
func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, status int, data map[string]any) {
	t, ok := s.pages[page]
	if !ok {
		s.log.Error("plantilla inexistente", "page", page)
		http.Error(w, "Error interno", http.StatusInternalServerError)
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	// Las pantallas de acceso van sin barra superior.
	data["NoHeader"] = page == "login.html" || page == "setup.html" || page == "age.html" || page == "login_code.html"
	data["Site"] = s.site()
	data["Contact"] = s.contactNote()
	data["Theme"] = themeColor
	if _, ok := data["Tab"]; !ok {
		data["Tab"] = adminTabs[page]
	}
	if sess := sessionFrom(r); sess != nil {
		data["User"] = sess.User
		data["CSRF"] = sess.CSRF
		data["SessionCode"] = sess.ShortCode()
		if u := sess.User; !u.IsAdmin {
			// Estado de la suscripción, para la cuenta y el aviso de renovación.
			now := s.store.Now()
			data["Subscribed"] = u.Subscribed(now)
			data["RenewURL"] = s.renewLink(u.Username)
			switch {
			case u.IsCollab():
				data["JoinURL"] = s.joinLink(u.Username)
				if u.Subscribed(now) {
					data["DaysLeft"] = int(u.ExpiresAt.Sub(now).Hours()/24) + 1
				}
			case u.PurchaseOnly():
				data["JoinURL"] = s.joinLink(u.Username)
			case u.Subscribed(now):
				days := int(u.ExpiresAt.Sub(now).Hours()/24) + 1
				data["DaysLeft"] = days
				data["ExpiresSoon"] = days <= 7
			default:
				data["SubEnded"] = true
			}
		}
	} else {
		data["RenewURL"] = s.renewLink("")
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base", data); err != nil {
		s.log.Error("pintando plantilla", "page", page, "err", err)
		http.Error(w, "Error interno", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	s.render(w, r, "error.html", status, map[string]any{"Message": msg, "Status": status})
}

// ---------- formato ----------

func (s *Server) fecha(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	t = t.In(s.cfg.Location)
	return fmt.Sprintf("%d %s %d", t.Day(), meses[t.Month()-1], t.Year())
}

func (s *Server) fechaHora(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	l := t.In(s.cfg.Location)
	return fmt.Sprintf("%s, %02d:%02d", s.fecha(t), l.Hour(), l.Minute())
}

func (s *Server) fechaISO(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(s.cfg.Location).Format("2006-01-02")
}

func duracion(sec float64) string {
	if sec <= 0 {
		return "—"
	}
	t := int(sec + 0.5)
	h, m, ss := t/3600, (t%3600)/60, t%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, ss)
	}
	return fmt.Sprintf("%d:%02d", m, ss)
}

func (s *Server) hace(t time.Time) string {
	if t.IsZero() {
		return "Nunca"
	}
	d := s.store.Now().Sub(t)
	switch {
	case d < 2*time.Minute:
		return "Ahora"
	case d < time.Hour:
		return fmt.Sprintf("Hace %d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return "Hace " + plural(int(d.Hours()), "hora", "horas")
	case d < 48*time.Hour:
		return "Ayer"
	case d < 30*24*time.Hour:
		return "Hace " + plural(int(d.Hours()/24), "día", "días")
	}
	return s.fecha(t)
}

// generatePassword crea una contraseña fácil de dictar (sin caracteres ambiguos).
func generatePassword() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	raw := []byte(strings.Repeat("x", 12))
	b := randomBytes(len(raw))
	for i := range raw {
		raw[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(raw)
}
