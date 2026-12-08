package server

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"plataforma/internal/store"
)

// Tu cuenta de administrador: ver tus datos, cambiar el usuario y la contraseña,
// y cerrar las sesiones abiertas en otros dispositivos.

var accountNotices = map[string]string{
	"usuario":  "Nombre de usuario cambiado.",
	"clave":    "Contraseña cambiada. Las demás sesiones se han cerrado.",
	"sesiones": "Sesiones de otros dispositivos cerradas.",
	"2fa-off":  "Verificación en dos pasos desactivada.",
}

func (s *Server) renderAccount(w http.ResponseWriter, r *http.Request, status int, problem string) {
	sess := sessionFrom(r)
	u, err := s.store.GetUser(sess.User.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "account.html", status, map[string]any{
		"Error":        problem,
		"Notice":       accountNotices[r.URL.Query().Get("ok")],
		"Sessions":     s.store.CountUserSessions(sess.User.ID),
		"TOTPOn":       u.TOTPOn,
		"RecoveryLeft": s.store.RecoveryLeft(u.ID),
	})
}

func (s *Server) handleAccountPage(w http.ResponseWriter, r *http.Request) {
	s.renderAccount(w, r, http.StatusOK, "")
}

func (s *Server) handleAccountUsername(w http.ResponseWriter, r *http.Request) {
	u := sessionFrom(r).User
	username := strings.TrimSpace(r.PostFormValue("username"))
	if !usernameRe.MatchString(username) {
		s.renderAccount(w, r, http.StatusBadRequest, "El usuario debe tener entre 3 y 32 caracteres: letras, números, punto, guion o guion bajo.")
		return
	}
	if _, err := s.store.Authenticate(u.Username, r.PostFormValue("current")); err != nil {
		s.renderAccount(w, r, http.StatusBadRequest, "La contraseña actual no es correcta.")
		return
	}
	err := s.store.RenameUser(u.ID, username)
	if errors.Is(err, store.ErrUsernameTaken) {
		s.renderAccount(w, r, http.StatusBadRequest, "Ya existe una cuenta con ese usuario.")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.log.Info("administrador renombrado", "antes", u.Username, "ahora", username)
	s.audit(r, "ajustes", "Cambió su nombre de usuario")
	redirect(w, r, "/admin/cuenta?ok=usuario")
}

func (s *Server) handleAccountPassword(w http.ResponseWriter, r *http.Request) {
	u := sessionFrom(r).User
	current, pw, pw2 := r.PostFormValue("current"), r.PostFormValue("password"), r.PostFormValue("password2")
	var problem string
	switch {
	case utf8.RuneCountInString(pw) < 10 || len(pw) > 200:
		problem = "La contraseña nueva debe tener al menos 10 caracteres."
	case pw != pw2:
		problem = "Las contraseñas nuevas no coinciden."
	}
	if problem == "" {
		if _, err := s.store.Authenticate(u.Username, current); err != nil {
			problem = "La contraseña actual no es correcta."
		}
	}
	if problem != "" {
		s.renderAccount(w, r, http.StatusBadRequest, problem)
		return
	}
	// Cambiarla cierra todas las sesiones; esta se abre de nuevo al momento.
	if err := s.store.SetPassword(u.ID, pw); err != nil {
		s.serverError(w, r, err)
		return
	}
	token, err := s.store.CreateSession(u.ID, s.clientIP(r), r.UserAgent(), false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.setSessionCookie(w, r, token)
	s.audit(r, "ajustes", "Cambió su contraseña")
	redirect(w, r, "/admin/cuenta?ok=clave")
}

func (s *Server) handleAccountSessions(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	if err := s.store.DeleteOtherSessions(sess.User.ID, sess.TokenHash); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ajustes", "Cerró sus otras sesiones")
	redirect(w, r, "/admin/cuenta?ok=sesiones")
}
