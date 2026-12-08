package server

import (
	"crypto/rand"
	"net/http"
	"regexp"

	"plataforma/internal/store"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)

// Mensajes tras una acción (se pasan por código para no reflejar texto arbitrario).
var notices = map[string]string{
	"ampliada":       "Acceso ampliado.",
	"ampliada-cobro": "Acceso ampliado y cobro anotado en Ingresos.",
	"fecha":          "Fecha de acceso actualizada.",
	"desactivada":    "Cuenta desactivada y sesión cerrada.",
	"activada":       "Cuenta activada.",
	"sesion":         "Sesión cerrada.",
	"eliminada":      "Cuenta eliminada.",
	"subido":         "Vídeo subido. Se está convirtiendo; aparecerá en la web cuando termine.",
	"guardado":       "Vídeo guardado.",
	"reintentando":   "Vídeo en cola de nuevo.",
	"video-borrado":  "Vídeo eliminado.",
	"whatsapp":       "WhatsApp guardado.",
	"aviso":          "Aviso quitado.",
	"compra":         "Compra añadida: ya puede ver el vídeo.",
	"compra-quitada": "Compra retirada.",
	"pago":           "Pago al colaborador anotado.",
	"pago-borrado":   "Pago al colaborador eliminado.",
	"opciones":       "Opciones guardadas.",
	"colab-videos":   "Vídeos del colaborador guardados.",
}

var editNotices = map[string]string{
	"doc":         "Documento guardado.",
	"doc-borrado": "Documento eliminado.",
}

type subscriberRow struct {
	*store.User
	Expired   bool
	DaysLeft  int
	Soon      bool
	Remind    string         // enlace de WhatsApp para avisarle de que caduca o ha caducado
	Purchases []*store.Video // vídeos comprados
	CanBuy    []*store.Video // vídeos a la venta que aún no tiene
}

func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListSubscribers()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	videos, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	bought, err := s.store.PurchasesByUser()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	byID := map[string]*store.Video{}
	var forSale []*store.Video
	for _, v := range videos {
		byID[v.ID] = v
		if v.Ready() && v.ForSale() {
			forSale = append(forSale, v)
		}
	}
	now := s.store.Now()
	rows := make([]subscriberRow, 0, len(users))
	active, expired, disabled, soon, alerts, buyers := 0, 0, 0, 0, 0, 0
	for _, u := range users {
		row := subscriberRow{User: u}
		if u.Alert != "" {
			alerts++
		}
		has := map[string]bool{}
		for _, id := range bought[u.ID] {
			if v := byID[id]; v != nil {
				row.Purchases = append(row.Purchases, v)
				has[id] = true
			}
		}
		for _, v := range forSale {
			if !has[v.ID] {
				row.CanBuy = append(row.CanBuy, v)
			}
		}
		switch {
		case u.Disabled:
			disabled++
		case u.PurchaseOnly():
			buyers++
		case !now.Before(u.ExpiresAt):
			row.Expired = true
			expired++
		default:
			active++
			row.DaysLeft = int(u.ExpiresAt.Sub(now).Hours()/24) + 1
			row.Soon = row.DaysLeft <= 7
			if row.Soon {
				soon++
			}
		}
		if !u.Disabled && (row.Soon || row.Expired) {
			row.Remind = s.reminderLink(u, now)
		}
		rows = append(rows, row)
	}
	summary := plural(active, "activa", "activas") + " · " + plural(expired, "caducada", "caducadas")
	if buyers > 0 {
		summary += " · " + plural(buyers, "solo compras", "solo compras")
	}
	if disabled > 0 {
		summary += " · " + plural(disabled, "desactivada", "desactivadas")
	}
	docCounts, err := s.store.ConsentCounts()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	views, err := s.viewStats()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	monthIncome, err := s.monthIncome()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	report, err := s.lastMonthReport()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "admin.html", http.StatusOK, map[string]any{
		"Report":          report,
		"DocCounts":       docCounts,
		"Views":           views,
		"MonthIncome":     monthIncome,
		"Usage":           s.diskUsage(videos, false),
		"Now":             s.store.Now(),
		"MonthName":       mesesLargos[s.store.Now().In(s.cfg.Location).Month()-1],
		"Prices":          s.planPrices(),
		"Subscribers":     rows,
		"Summary":         summary,
		"Active":          active,
		"ExpiredCount":    expired,
		"SoonCount":       soon,
		"DisabledCount":   disabled,
		"AlertCount":      alerts,
		"ForSale":         len(forSale),
		"Videos":          videos,
		"Notice":          notices[r.URL.Query().Get("ok")],
		"Renewed":         s.renewedNotice(r),
		"SuggestPassword": generatePassword(),
		"MaxUploadGB":     float64(s.cfg.MaxUploadSize) / (1 << 30),
	})
}

func randomBytes(n int) []byte {
	// Muestreo por rechazo para que todos los caracteres sean igual de probables.
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			panic(err)
		}
		for _, b := range buf {
			if b < 220 && len(out) < n { // 220 = 4 × 55, múltiplo del alfabeto
				out = append(out, b)
			}
		}
	}
	return out
}
