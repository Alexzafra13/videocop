package server

import (
	"net/url"
	"strings"
	"time"

	"plataforma/internal/store"
)

// normalizePhone deja un número de WhatsApp en el formato de wa.me: solo dígitos,
// con prefijo de país. Acepta espacios, guiones, paréntesis, «+» y «00» delante.
// Un móvil español de 9 cifras sin prefijo recibe el 34. Vacío es válido (sin número).
func normalizePhone(in string) (string, bool) {
	in = strings.TrimSpace(in)
	if in == "" {
		return "", true
	}
	var b strings.Builder
	plus := false
	for _, r := range in {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && !plus && b.Len() == 0:
			plus = true
		case r == ' ', r == '-', r == '.', r == '(', r == ')':
		default:
			return "", false
		}
	}
	d := strings.TrimPrefix(b.String(), "00")
	if len(d) == 9 && strings.ContainsRune("67", rune(d[0])) {
		d = "34" + d
	}
	if len(d) < 8 || len(d) > 15 || d[0] == '0' {
		return "", false
	}
	return d, true
}

// waLink crea un enlace que abre WhatsApp con el mensaje escrito. Sin número,
// WhatsApp deja elegir a quién enviarlo.
func waLink(phone, text string) string {
	q := strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	return "https://wa.me/" + phone + "?text=" + q
}

// prettyPhone muestra el número con el «+» delante y agrupado de tres en tres.
func prettyPhone(d string) string {
	if d == "" {
		return ""
	}
	cc := 2
	if strings.HasPrefix(d, "1") || strings.HasPrefix(d, "7") {
		cc = 1
	} else if len(d) > 11 {
		cc = 3
	}
	if cc >= len(d) {
		return "+" + d
	}
	rest := d[cc:]
	var parts []string
	for len(rest) > 3 {
		parts = append(parts, rest[:3])
		rest = rest[3:]
	}
	parts = append(parts, rest)
	return "+" + d[:cc] + " " + strings.Join(parts, " ")
}

// renewLink: mensaje del suscriptor al creador para renovar (vacío si no hay WhatsApp configurado).
func (s *Server) renewLink(username string) string {
	wa := s.whatsappNumber()
	if wa == "" {
		return ""
	}
	text := "Hola, quiero renovar mi acceso a " + s.site() + "."
	if username != "" {
		text = "Hola, soy " + username + ". Quiero renovar mi acceso a " + s.site() + "."
	}
	return waLink(wa, text)
}

// reminderLink: aviso del creador a un suscriptor cuyo acceso termina o ha terminado.
func (s *Server) reminderLink(u *store.User, now time.Time) string {
	var text string
	if now.Before(u.ExpiresAt) {
		text = "Hola " + u.Username + ", tu acceso a " + s.site() + " termina el " + s.fecha(u.ExpiresAt) +
			". Si quieres seguir, dime y te lo renuevo."
	} else {
		text = "Hola " + u.Username + ", tu acceso a " + s.site() + " terminó el " + s.fecha(u.ExpiresAt) +
			". Si quieres volver, dime y te lo activo de nuevo."
	}
	return waLink(u.Phone, text)
}

// credentialsLink: datos de acceso listos para enviar por WhatsApp.
func (s *Server) credentialsLink(u *store.User, password, loginURL string) string {
	text := "Hola " + u.Username + ", estos son tus datos de acceso a " + s.site() + ":\n\n" +
		"Web: " + loginURL + "\nUsuario: " + u.Username + "\nContraseña: " + password +
		"\nAcceso hasta: " + s.fecha(u.ExpiresAt) +
		"\n\nConsejo: ábrela en el navegador del móvil y añádela a la pantalla de inicio."
	return waLink(u.Phone, text)
}
