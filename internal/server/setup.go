package server

import (
	"net/http"
	"plataforma/internal/store"
	"strings"
	"time"
	"unicode/utf8"
)

// setupGate envía todas las páginas al asistente mientras no exista ningún administrador.
func (s *Server) setupGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.needsSetup.Load() {
			p := r.URL.Path
			if p != "/setup" && p != "/healthz" && p != "/robots.txt" && p != "/manifest.webmanifest" &&
				!strings.HasPrefix(p, "/static/") && !strings.HasPrefix(p, "/icon-") && p != "/apple-touch-icon.png" {
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					redirect(w, r, "/setup")
				} else {
					http.Error(w, "Completa primero la configuración inicial en /setup", http.StatusServiceUnavailable)
				}
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleSetupPage(w http.ResponseWriter, r *http.Request) {
	if !s.needsSetup.Load() {
		redirect(w, r, "/login")
		return
	}
	s.render(w, r, "setup.html", http.StatusOK, map[string]any{"SiteValue": s.site(), "Username": "admin"})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if n, err := s.store.CountAdmins(); err != nil || n > 0 {
		s.needsSetup.Store(false)
		redirect(w, r, "/login")
		return
	}

	site := strings.TrimSpace(r.PostFormValue("site"))
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	confirm := r.PostFormValue("password2")

	var problem string
	switch {
	case site == "" || utf8.RuneCountInString(site) > 60:
		problem = "El nombre de la web debe tener entre 1 y 60 caracteres."
	case !usernameRe.MatchString(username):
		problem = "El usuario debe tener entre 3 y 32 caracteres: letras, números, punto, guion o guion bajo."
	case utf8.RuneCountInString(password) < 10:
		problem = "La contraseña debe tener al menos 10 caracteres."
	case password != confirm:
		problem = "Las contraseñas no coinciden."
	}
	if problem != "" {
		s.render(w, r, "setup.html", http.StatusBadRequest, map[string]any{
			"Error": problem, "SiteValue": site, "Username": username,
		})
		return
	}

	u, err := s.store.CreateUser(username, password, true, time.Time{})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.store.SetSetting("site_name", site); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.siteName.Store(site)
	s.needsSetup.Store(false)
	s.log.Info("configuración inicial completada", "admin", username)

	token, err := s.store.CreateSession(u.ID, s.clientIP(r), r.UserAgent(), false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.setSessionCookie(w, r, token)
	redirect(w, r, "/admin")
}

// ---------- ajustes ----------

var settingsNotices = map[string]string{
	"1":          "Ajustes guardados.",
	"copia":      "Copia de seguridad hecha.",
	"original":   "Original borrado.",
	"originales": "Originales borrados.",
}

func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	s.renderSettings(w, r, http.StatusOK, map[string]any{
		"SiteValue":     s.site(),
		"ContactValue":  s.contactNote(),
		"WhatsAppValue": prettyPhone(s.whatsappNumber()),
		"Legal":         s.legalValues(),
		"IOSNativeFS":   s.iosNativeFS(),
		"ShareBlock":    s.shareBlock(),
		"Notice":        settingsNotices[r.URL.Query().Get("ok")],
	})
}

// renderSettings añade a la página de ajustes las copias y el almacenamiento.
func (s *Server) renderSettings(w http.ResponseWriter, r *http.Request, status int, data map[string]any) {
	videos, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	usage := s.diskUsage(videos, r.URL.Query().Get("ok") != "")
	var withOriginal []*store.Video
	for _, v := range videos {
		if usage.HasOriginal[v.ID] && v.Ready() {
			withOriginal = append(withOriginal, v)
		}
	}
	data["Backups"] = s.listBackups()
	data["Usage"] = usage
	data["WithOriginal"] = withOriginal
	data["KeepOriginals"] = s.cfg.KeepOriginals
	if _, ok := data["Legal"]; !ok {
		data["Legal"] = s.legalValues()
	}
	if _, ok := data["IOSNativeFS"]; !ok {
		data["IOSNativeFS"] = s.iosNativeFS()
	}
	if _, ok := data["ShareBlock"]; !ok {
		data["ShareBlock"] = s.shareBlock()
	}
	s.render(w, r, "settings.html", status, data)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	site := strings.TrimSpace(r.PostFormValue("site"))
	contact := strings.TrimSpace(r.PostFormValue("contact"))
	waRaw := r.PostFormValue("whatsapp")
	wa, waOK := normalizePhone(waRaw)
	var problem string
	switch {
	case site == "" || utf8.RuneCountInString(site) > 60:
		problem = "El nombre de la web es obligatorio (máximo 60 caracteres)."
	case utf8.RuneCountInString(contact) > 300:
		problem = "El mensaje de contacto admite hasta 300 caracteres."
	case !waOK:
		problem = "El número de WhatsApp no es válido. Escríbelo con el prefijo del país, por ejemplo +34 600 123 456."
	}
	if problem != "" {
		s.renderSettings(w, r, http.StatusBadRequest, map[string]any{
			"Error":         problem,
			"SiteValue":     site,
			"ContactValue":  contact,
			"WhatsAppValue": waRaw,
			"Legal":         s.legalValues(),
		})
		return
	}
	if err := s.store.SetSetting("whatsapp", wa); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.whatsapp.Store(wa)
	if err := s.store.SetSetting("site_name", site); err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.store.SetSetting("contact", contact); err != nil {
		s.serverError(w, r, err)
		return
	}
	iosfs := ""
	if r.PostFormValue("ios_native_fs") == "1" {
		iosfs = "1"
	}
	if err := s.store.SetSetting(settingIOSNativeFS, iosfs); err != nil {
		s.serverError(w, r, err)
		return
	}
	shareBlk := ""
	if r.PostFormValue(settingShareBlk) == "1" {
		shareBlk = "1"
	}
	if err := s.store.SetSetting(settingShareBlk, shareBlk); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.siteName.Store(site)
	s.contact.Store(contact)
	if problem, err := s.saveLegal(r); err != nil {
		s.serverError(w, r, err)
		return
	} else if problem != "" {
		s.renderSettings(w, r, http.StatusBadRequest, map[string]any{
			"Error": problem, "SiteValue": site, "ContactValue": contact, "WhatsAppValue": waRaw, "Legal": s.legalValues(),
		})
		return
	}
	s.audit(r, "ajustes", "Cambió los ajustes")
	redirect(w, r, "/admin/ajustes?ok=1")
}

const settingIOSNativeFS = "ios_native_fs"

// iosNativeFS indica si en iPhone se usa la pantalla completa del sistema
// (sin barras, pero sin la marca de agua de la página) en vez de la propia.
func (s *Server) iosNativeFS() bool { return s.store.GetSetting(settingIOSNativeFS, "") == "1" }
