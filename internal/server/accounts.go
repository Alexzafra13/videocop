package server

// Cuentas: crear, renovar, caducidad, activar, contraseñas y compras sueltas.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"plataforma/internal/store"
)

func (s *Server) userFromPath(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	u, err := s.store.GetUser(id)
	if err != nil || u.IsAdmin {
		s.notFound(w, r)
		return nil, false
	}
	return u, true
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := strings.TrimSpace(r.PostFormValue("password"))
	months, _ := strconv.Atoi(r.PostFormValue("months"))
	phone, phoneOK := normalizePhone(r.PostFormValue("phone"))

	var problem string
	switch {
	case !phoneOK:
		problem = "El WhatsApp no es válido. Escríbelo con el prefijo del país, por ejemplo +34 600 123 456, o déjalo vacío."
	case !usernameRe.MatchString(username):
		problem = "El usuario debe tener entre 3 y 32 caracteres: letras, números, punto, guion o guion bajo."
	case utf8.RuneCountInString(password) < 8:
		problem = "La contraseña debe tener al menos 8 caracteres."
	case months < 0 || months > 24:
		problem = "Elige una duración válida."
	}
	charged, chargedOK := s.chargedAmount(r, months)
	if problem == "" && months > 0 && !chargedOK {
		problem = "El importe cobrado no es válido. Escríbelo como 19,99, o déjalo vacío para usar el precio de la tarifa."
	}
	if problem == "" {
		var expires time.Time // 0 meses: cuenta de solo compras, sin suscripción
		if months > 0 {
			expires = s.store.Now().AddDate(0, months, 0)
		}
		u, err := s.store.CreateUser(username, password, false, expires)
		if errors.Is(err, store.ErrUsernameTaken) {
			problem = "Ya existe una cuenta con ese usuario."
		} else if err != nil {
			s.serverError(w, r, err)
			return
		} else {
			if phone != "" {
				if err := s.store.SetPhone(u.ID, phone); err != nil {
					s.serverError(w, r, err)
					return
				}
				u.Phone = phone
			}
			if months > 0 && charged > 0 {
				if err := s.store.AddPayment(u.ID, u.Username, months, charged, ""); err != nil {
					s.serverError(w, r, err)
					return
				}
			}
			s.audit(r, "cuenta", "Creó la cuenta · "+u.Username)
			s.renderCredentials(w, r, "Cuenta creada", u, password)
			return
		}
	}
	s.renderError(w, r, http.StatusBadRequest, problem)
}

func (s *Server) renderCredentials(w http.ResponseWriter, r *http.Request, title string, u *store.User, password string) {
	loginURL := s.baseURL(r) + "/login"
	s.render(w, r, "credentials.html", http.StatusOK, map[string]any{
		"Heading":    title,
		"Account":    u,
		"Password":   password,
		"LoginURL":   loginURL,
		"SendLink":   s.credentialsLink(u, password, loginURL),
		"PhoneLabel": prettyPhone(u.Phone),
	})
}

// handleClearAlert quita el aviso de actividad sospechosa de una cuenta.
func (s *Server) handleClearAlert(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.ClearAlert(u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.store.ClearLogins(u.ID) // empieza de cero la cuenta de sitios
	s.userDone(w, r, u, "aviso")
}

func (s *Server) handleSetPhone(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	phone, valid := normalizePhone(r.PostFormValue("phone"))
	if !valid {
		s.renderError(w, r, http.StatusBadRequest, "El WhatsApp no es válido. Escríbelo con el prefijo del país, por ejemplo +34 600 123 456, o déjalo vacío para quitarlo.")
		return
	}
	if err := s.store.SetPhone(u.ID, phone); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "whatsapp")
}

func (s *Server) handleExtendUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	months, _ := strconv.Atoi(r.PostFormValue("months"))
	if months < 1 || months > 24 {
		months = 1
	}
	charged, ok := s.chargedAmount(r, months)
	if !ok {
		s.renderError(w, r, http.StatusBadRequest, "El importe cobrado no es válido. Escríbelo como 19,99, o déjalo vacío para usar el precio de la tarifa.")
		return
	}
	if _, err := s.store.ExtendUser(u.ID, months); err != nil {
		s.serverError(w, r, err)
		return
	}
	if charged > 0 {
		if err := s.store.AddPayment(u.ID, u.Username, months, charged, ""); err != nil {
			s.serverError(w, r, err)
			return
		}
		s.renewDone(w, r, u, "ampliada-cobro")
		return
	}
	s.renewDone(w, r, u, "ampliada")
}

func (s *Server) handleSetExpiry(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	d, err := time.ParseInLocation("2006-01-02", r.PostFormValue("date"), s.cfg.Location)
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Fecha no válida.")
		return
	}
	// El acceso dura hasta el final del día elegido (23:59:59).
	if err := s.store.SetExpiry(u.ID, d.AddDate(0, 0, 1).Add(-time.Second)); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "fecha")
}

func (s *Server) handleDisableUser(disabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.userFromPath(w, r)
		if !ok {
			return
		}
		if err := s.store.SetDisabled(u.ID, disabled); err != nil {
			s.serverError(w, r, err)
			return
		}
		if disabled {
			s.userDone(w, r, u, "desactivada")
			return
		}
		// Al reactivarla se empieza de cero la cuenta de sitios desde los que ha entrado.
		s.store.ClearLogins(u.ID)
		if strings.Contains(u.Alert, "cuenta compartida") {
			s.store.ClearAlert(u.ID)
		}
		s.userDone(w, r, u, "activada")
	}
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	pw := generatePassword()
	if err := s.store.SetPassword(u.ID, pw); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "cuenta", "Generó una contraseña nueva · "+u.Username)
	s.renderCredentials(w, r, "Contraseña nueva", u, pw)
}

func (s *Server) handleLogoutUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteUserSessions(u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "sesion")
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteUser(u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "eliminada")
}

// ---------- vídeos ----------

// handleAddPurchase da a una cuenta acceso a un vídeo comprado.
func (s *Server) handleAddPurchase(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	v, err := s.store.GetVideo(r.PostFormValue("video"))
	if err != nil || !v.ForSale() {
		s.renderError(w, r, http.StatusBadRequest, "Elige un vídeo que esté a la venta.")
		return
	}
	if err := s.store.AddPurchase(u.ID, v.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "compra")
}

// handleRemovePurchase retira el acceso a un vídeo comprado.
func (s *Server) handleRemovePurchase(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.RemovePurchase(u.ID, r.PostFormValue("video")); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "compra-quitada")
}

// renewDone: tras renovar, vuelve al panel con un botón para confirmárselo por WhatsApp.
func (s *Server) renewDone(w http.ResponseWriter, r *http.Request, u *store.User, code string) {
	if u.IsCollab() {
		s.userDone(w, r, u, code)
		return
	}
	s.audit(r, "cuenta", userAuditText[code]+" · "+u.Username)
	redirect(w, r, "/admin?ok="+code+"&u="+strconv.FormatInt(u.ID, 10)+"#cuentas")
}

type renewedView struct {
	Username string
	Link     string
}

// renewedNotice: la cuenta recién renovada (para el botón de confirmación), si la hay.
func (s *Server) renewedNotice(r *http.Request) *renewedView {
	q := r.URL.Query()
	if !strings.HasPrefix(q.Get("ok"), "ampliada") {
		return nil
	}
	id, err := strconv.ParseInt(q.Get("u"), 10, 64)
	if err != nil {
		return nil
	}
	u, err := s.store.GetUser(id)
	if err != nil {
		return nil
	}
	return &renewedView{Username: u.Username, Link: s.renewedLink(u)}
}
