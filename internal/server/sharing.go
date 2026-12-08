package server

import (
	"net"
	"net/http"
	"strings"
	"time"

	"plataforma/internal/store"
)

// Cuentas compartidas.
//
// Cada cuenta solo puede tener una sesión abierta, así que si varias personas
// la usan se van echando unas a otras y entran una y otra vez desde redes y
// aparatos distintos. Se anota cada inicio de sesión (la red aproximada y el
// tipo de aparato, nunca la IP completa) y, si en 24 horas hay demasiados
// sitios distintos, se avisa en el panel. Si el administrador lo activa en
// Ajustes, la cuenta se desactiva sola.

const (
	shareWindow     = 24 * time.Hour
	shareNets       = 4 // redes distintas
	shareDevices    = 3 // aparatos distintos
	shareLogins     = 8 // inicios de sesión, si además hay más de un sitio
	settingShareBlk = "share_block"
	alertShared     = "Ha entrado desde %s en 24 horas (posible cuenta compartida)"
)

// loginNet reduce la IP a su red aproximada: /16 en IPv4 (los móviles cambian de
// IP a menudo dentro de la misma red) y /48 en IPv6.
func loginNet(ip string) string {
	p := net.ParseIP(ip)
	if p == nil {
		return ip
	}
	if v4 := p.To4(); v4 != nil {
		return net.IP(v4).Mask(net.CIDRMask(16, 32)).String() + "/16"
	}
	return p.Mask(net.CIDRMask(48, 128)).String() + "/48"
}

// loginDevice resume el navegador en «sistema · navegador» (p. ej. «iPhone · Safari»).
func loginDevice(ua string) string {
	l := strings.ToLower(ua)
	os := "Otro"
	switch {
	case strings.Contains(l, "iphone"):
		os = "iPhone"
	case strings.Contains(l, "ipad"):
		os = "iPad"
	case strings.Contains(l, "android"):
		os = "Android"
	case strings.Contains(l, "windows"):
		os = "Windows"
	case strings.Contains(l, "mac os"), strings.Contains(l, "macintosh"):
		os = "Mac"
	case strings.Contains(l, "linux"), strings.Contains(l, "cros"):
		os = "Linux"
	}
	br := "otro navegador"
	switch {
	case strings.Contains(l, "edg/"), strings.Contains(l, "edga/"), strings.Contains(l, "edgios/"):
		br = "Edge"
	case strings.Contains(l, "samsungbrowser"):
		br = "Samsung Internet"
	case strings.Contains(l, "firefox/"), strings.Contains(l, "fxios/"):
		br = "Firefox"
	case strings.Contains(l, "opr/"), strings.Contains(l, "opera"):
		br = "Opera"
	case strings.Contains(l, "chrome/"), strings.Contains(l, "crios/"):
		br = "Chrome"
	case strings.Contains(l, "safari/"):
		br = "Safari"
	}
	return os + " · " + br
}

// shareBlock indica si las cuentas que parecen compartidas se desactivan solas.
func (s *Server) shareBlock() bool { return s.store.GetSetting(settingShareBlk, "") == "1" }

// checkSharing anota el inicio de sesión y mira si la cuenta parece compartida.
// Devuelve true si la cuenta se ha desactivado (y el inicio de sesión no debe seguir).
func (s *Server) checkSharing(r *http.Request, u *store.User, ip string) bool {
	if u.IsAdmin || u.IsCollab() {
		return false
	}
	if err := s.store.AddLogin(u.ID, loginNet(ip), loginDevice(r.UserAgent())); err != nil {
		s.log.Error("no se pudo anotar el acceso", "err", err)
		return false
	}
	logins, err := s.store.LoginsSince(u.ID, s.store.Now().Add(-shareWindow))
	if err != nil {
		s.log.Error("no se pudieron leer los accesos", "err", err)
		return false
	}
	nets, devices := map[string]bool{}, map[string]bool{}
	for _, l := range logins {
		nets[l.Net] = true
		devices[l.Device] = true
	}
	shared := len(nets) >= shareNets || len(devices) >= shareDevices ||
		(len(logins) >= shareLogins && (len(nets) > 1 || len(devices) > 1))
	if !shared {
		return false
	}
	places := plural(max(len(nets), len(devices)), "sitio distinto", "sitios distintos")
	alert := strings.Replace(alertShared, "%s", places, 1)
	block := s.shareBlock()
	if block {
		alert += " · desactivada automáticamente"
	}
	if u.Alert != alert {
		if err := s.store.SetAlert(u.ID, alert, s.store.Now()); err != nil {
			s.log.Error("no se pudo guardar el aviso", "err", err)
		}
		s.log.Warn("posible cuenta compartida", "usuario", u.Username, "redes", len(nets), "aparatos", len(devices), "accesos", len(logins))
	}
	if !block {
		return false
	}
	if err := s.store.SetDisabled(u.ID, true); err != nil {
		s.log.Error("no se pudo desactivar la cuenta", "err", err)
		return false
	}
	s.store.DeleteUserSessions(u.ID)
	s.auditAs(r, "sistema", "cuenta", "Desactivó la cuenta por parecer compartida · "+u.Username)
	return true
}
