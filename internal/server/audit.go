package server

import (
	"net/http"
	"strconv"
)

// Registro de actividad: lo que se hace desde el panel y los accesos a la cuenta
// del administrador, para saber quién cambió qué si algo no cuadra.

var auditKinds = []struct{ Key, Label string }{
	{"acceso", "Accesos"},
	{"cuenta", "Cuentas"},
	{"cobro", "Cobros y pagos"},
	{"video", "Contenido"},
	{"ajustes", "Ajustes y seguridad"},
	{"copia", "Copias"},
}

// audit anota una acción hecha por quien tiene la sesión de r.
func (s *Server) audit(r *http.Request, kind, text string) {
	who := ""
	if sess := sessionFrom(r); sess != nil {
		who = sess.User.Username
	}
	s.auditAs(r, who, kind, text)
}

func (s *Server) auditAs(r *http.Request, who, kind, text string) {
	if err := s.store.AddAudit(who, s.clientIP(r), kind, text); err != nil {
		s.log.Warn("registro de actividad", "err", err)
	}
}

func (s *Server) handleAuditPage(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("tipo")
	valid := kind == ""
	for _, k := range auditKinds {
		valid = valid || k.Key == kind
	}
	if !valid {
		kind = ""
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("p"))
	if page < 0 {
		page = 0
	}
	const per = 100
	list, err := s.store.ListAudit(kind, per+1, page*per)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	more := len(list) > per
	if more {
		list = list[:per]
	}
	s.render(w, r, "audit.html", http.StatusOK, map[string]any{
		"Entries": list, "Kinds": auditKinds, "Kind": kind, "Page": page, "More": more,
	})
}
