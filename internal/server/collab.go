package server

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"plataforma/internal/store"
)

// Cuentas de colaborador.
//
// Un colaborador es alguien que ha participado contigo en algunos vídeos. Su
// cuenta no tiene suscripción: ve completos los vídeos en los que participa y,
// en su panel (/colaborador), cuántas veces se ha comprado cada uno, lo que le
// corresponde según su porcentaje y cuántos suscriptores tiene la web. Nunca ve
// teléfonos, y los nombres de usuario salen ocultos salvo que lo actives.

const settingCollabNames = "collab_names" // "1": los colaboradores ven los usuarios completos

func (s *Server) collabShowsNames() bool { return s.store.GetSetting(settingCollabNames, "") == "1" }

// requireCollab exige una cuenta de colaborador activa.
func (s *Server) requireCollab(h http.HandlerFunc) http.HandlerFunc {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		if !sessionFrom(r).User.IsCollab() {
			s.notFound(w, r)
			return
		}
		h(w, r)
	})
}

// maskName oculta parte de un nombre de usuario: «laura23» → «la•••3».
func maskName(name string) string {
	r := []rune(name)
	switch {
	case len(r) == 0:
		return "•••"
	case len(r) <= 3:
		return string(r[:1]) + "•••"
	}
	return string(r[:2]) + "•••" + string(r[len(r)-1:])
}

// share aplica un porcentaje a una cantidad en céntimos.
func share(cents, pct int) int { return cents * pct / 100 }

type saleView struct {
	Buyer string
	Price int
	At    time.Time
}

type collabVideo struct {
	*store.Video
	Share   int
	Sales   []saleView
	Revenue int // total vendido, en céntimos
	Earned  int // lo que le corresponde
}

type subView struct {
	Name    string
	Since   time.Time
	Until   time.Time
	Expires bool // caduca en 7 días o menos
}

// handleCollabPanel es el panel del colaborador: sus vídeos, ventas y suscriptores.
func (s *Server) handleCollabPanel(w http.ResponseWriter, r *http.Request) {
	u := sessionFrom(r).User
	shares, err := s.store.CollabShares(u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	videos, err := s.store.ListVideos(true, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var mine []*collabVideo
	byID := map[string]*collabVideo{}
	var ids []string
	for _, v := range videos {
		if pct, ok := shares[v.ID]; ok {
			cv := &collabVideo{Video: v, Share: pct}
			mine = append(mine, cv)
			byID[v.ID] = cv
			ids = append(ids, v.ID)
		}
	}
	sales, err := s.store.SalesOf(ids)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	names := s.collabShowsNames()
	now := s.store.Now()
	loc := s.cfg.Location
	y, m, _ := now.In(loc).Date()
	monthStart := time.Date(y, m, 1, 0, 0, 0, 0, loc)
	var totalSales, totalRevenue, totalEarned, monthSales, monthEarned int
	for _, sl := range sales {
		cv := byID[sl.VideoID]
		if cv == nil {
			continue
		}
		buyer := sl.Username
		if !names {
			buyer = maskName(buyer)
		}
		cv.Sales = append(cv.Sales, saleView{Buyer: buyer, Price: sl.PriceCents, At: sl.CreatedAt})
		cv.Revenue += sl.PriceCents
		totalSales++
		if !sl.CreatedAt.Before(monthStart) {
			monthSales++
			monthEarned += share(sl.PriceCents, cv.Share)
		}
	}
	for _, cv := range mine {
		cv.Earned = share(cv.Revenue, cv.Share)
		totalRevenue += cv.Revenue
		totalEarned += cv.Earned
	}

	subs, err := s.store.ListSubscribers()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var active []subView
	newSubs, soon := 0, 0
	for _, sub := range subs {
		if !sub.Subscribed(now) {
			continue
		}
		name := sub.Username
		if !names {
			name = maskName(name)
		}
		sv := subView{Name: name, Since: sub.CreatedAt, Until: sub.ExpiresAt, Expires: sub.ExpiresAt.Sub(now) <= 7*24*time.Hour}
		if sv.Expires {
			soon++
		}
		if now.Sub(sub.CreatedAt) <= 30*24*time.Hour {
			newSubs++
		}
		active = append(active, sv)
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Since.After(active[j].Since) })

	payouts, err := s.store.Payouts(u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	paid := sumPayouts(payouts)
	views, err := s.viewStats()
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	s.render(w, r, "collab.html", http.StatusOK, map[string]any{
		"Payouts":      payouts,
		"Paid":         paid,
		"Pending":      max(totalEarned-paid, 0),
		"Views":        views,
		"Videos":       mine,
		"TotalSales":   totalSales,
		"TotalRevenue": totalRevenue,
		"TotalEarned":  totalEarned,
		"MonthSales":   monthSales,
		"MonthEarned":  monthEarned,
		"MonthName":    mesesLargos[m-1],
		"ActiveSubs":   active,
		"NewSubs":      newSubs,
		"SoonSubs":     soon,
		"ShowNames":    names,
	})
}

var mesesLargos = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// ---------- administración de colaboradores ----------

type collabRow struct {
	*store.User
	Videos  []collabVideo // vídeos en los que participa (sin ventas detalladas)
	Sales   int
	Revenue int
	Earned  int
	Paid    int
	Pending int
	Payouts []store.Payout
	Has     map[string]bool
}

func (s *Server) handleCollaboratorsPage(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListCollaborators()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	videos, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	collabs, err := s.store.VideoCollaborators()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ids := make([]string, 0, len(videos))
	for _, v := range videos {
		ids = append(ids, v.ID)
	}
	sales, err := s.store.SalesOf(ids)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	soldCount, soldSum := map[string]int{}, map[string]int{}
	for _, sl := range sales {
		soldCount[sl.VideoID]++
		soldSum[sl.VideoID] += sl.PriceCents
	}
	rows := make([]*collabRow, 0, len(users))
	byUser := map[int64]*collabRow{}
	for _, u := range users {
		row := &collabRow{User: u, Has: map[string]bool{}}
		rows = append(rows, row)
		byUser[u.ID] = row
	}
	for _, v := range videos {
		for _, c := range collabs[v.ID] {
			row := byUser[c.UserID]
			if row == nil {
				continue
			}
			row.Has[v.ID] = true
			row.Videos = append(row.Videos, collabVideo{Video: v, Share: c.Share, Revenue: soldSum[v.ID], Earned: share(soldSum[v.ID], c.Share)})
			row.Sales += soldCount[v.ID]
			row.Revenue += soldSum[v.ID]
			row.Earned += share(soldSum[v.ID], c.Share)
		}
	}
	payouts, err := s.store.Payouts(0)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, p := range payouts {
		if row := byUser[p.UserID]; row != nil {
			row.Payouts = append(row.Payouts, p)
			row.Paid += p.AmountCents
		}
	}
	for _, row := range rows {
		row.Pending = max(row.Earned-row.Paid, 0)
	}
	var ready []*store.Video
	for _, v := range videos {
		if v.Ready() {
			ready = append(ready, v)
		}
	}
	s.render(w, r, "collaborators.html", http.StatusOK, map[string]any{
		"Collaborators":   rows,
		"AllVideos":       ready,
		"ShowNames":       s.collabShowsNames(),
		"Notice":          notices[r.URL.Query().Get("ok")],
		"SuggestPassword": generatePassword(),
	})
}

func (s *Server) handleCreateCollaborator(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := strings.TrimSpace(r.PostFormValue("password"))
	phone, phoneOK := normalizePhone(r.PostFormValue("phone"))
	var problem string
	switch {
	case !phoneOK:
		problem = "El WhatsApp no es válido. Escríbelo con el prefijo del país, por ejemplo +34 600 123 456, o déjalo vacío."
	case !usernameRe.MatchString(username):
		problem = "El usuario debe tener entre 3 y 32 caracteres: letras, números, punto, guion o guion bajo."
	case utf8.RuneCountInString(password) < 8:
		problem = "La contraseña debe tener al menos 8 caracteres."
	}
	if problem != "" {
		s.renderError(w, r, http.StatusBadRequest, problem)
		return
	}
	u, err := s.store.CreateCollaborator(username, password)
	if errors.Is(err, store.ErrUsernameTaken) {
		s.renderError(w, r, http.StatusBadRequest, "Ya existe una cuenta con ese usuario.")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if phone != "" {
		if err := s.store.SetPhone(u.ID, phone); err != nil {
			s.serverError(w, r, err)
			return
		}
		u.Phone = phone
	}
	s.audit(r, "cuenta", "Creó el colaborador · "+u.Username)
	s.renderCredentials(w, r, "Colaborador creado", u, password)
}

// handleCollabOptions guarda si los colaboradores ven los usuarios completos.
func (s *Server) handleCollabOptions(w http.ResponseWriter, r *http.Request) {
	v := ""
	if r.PostFormValue("names") == "1" {
		v = "1"
	}
	if err := s.store.SetSetting(settingCollabNames, v); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "ajustes", "Cambió la privacidad de los colaboradores")
	redirect(w, r, "/admin/colaboradores?ok=opciones")
}

// handleSetCollabVideos fija los vídeos de un colaborador desde su ficha.
func (s *Server) handleSetCollabVideos(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if !u.IsCollab() {
		s.notFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Formulario no válido.")
		return
	}
	pct, ok := parseShare(r.PostFormValue("share"))
	if !ok {
		s.renderError(w, r, http.StatusBadRequest, "El porcentaje debe ser un número entre 0 y 100.")
		return
	}
	var ids []string
	for _, id := range r.PostForm["video"] {
		if videoIDRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	if err := s.store.SetCollaboratorVideos(u.ID, ids, pct); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "cuenta", "Cambió los vídeos de "+u.Username)
	redirect(w, r, "/admin/colaboradores?ok=colab-videos")
}

// parseShare lee un porcentaje entero de 0 a 100 («30», «30 %»). Vacío es 0.
func parseShare(in string) (int, bool) {
	in = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(in), "%"))
	if in == "" {
		return 0, true
	}
	n, err := strconv.Atoi(in)
	return n, err == nil && n >= 0 && n <= 100
}

// userDone vuelve a la lista de la que viene la cuenta tras una acción.
func (s *Server) userDone(w http.ResponseWriter, r *http.Request, u *store.User, code string) {
	if text, ok := userAuditText[code]; ok {
		s.audit(r, "cuenta", text+" · "+u.Username)
	}
	if u.IsCollab() {
		redirect(w, r, "/admin/colaboradores?ok="+code)
		return
	}
	redirect(w, r, "/admin?ok="+code+"#cuentas")
}

// userAuditText describe en el registro de actividad cada acción sobre una cuenta.
var userAuditText = map[string]string{
	"aviso":          "Quitó el aviso de descarga",
	"whatsapp":       "Cambió el WhatsApp",
	"ampliada":       "Renovó la cuenta",
	"ampliada-cobro": "Renovó la cuenta",
	"fecha":          "Cambió la fecha de caducidad",
	"desactivada":    "Desactivó la cuenta",
	"activada":       "Activó la cuenta",
	"sesion":         "Cerró su sesión",
	"eliminada":      "Eliminó la cuenta",
	"compra":         "Le dio una compra",
	"compra-quitada": "Le quitó una compra",
	"pago":           "Anotó un pago al colaborador",
	"colab-videos":   "Cambió los vídeos del colaborador",
}
