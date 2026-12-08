package server

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"plataforma/internal/store"
)

// Liquidaciones: lo que se ha pagado a cada colaborador y lo que queda pendiente.

// collabEarned calcula lo que le corresponde a un colaborador por todas sus ventas.
func (s *Server) collabEarned(userID int64) (int, error) {
	shares, err := s.store.CollabShares(userID)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, len(shares))
	for id := range shares {
		ids = append(ids, id)
	}
	sales, err := s.store.SalesOf(ids)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, sl := range sales {
		n += share(sl.PriceCents, shares[sl.VideoID])
	}
	return n, nil
}

func sumPayouts(ps []store.Payout) int {
	n := 0
	for _, p := range ps {
		n += p.AmountCents
	}
	return n
}

func (s *Server) handleAddPayout(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if !u.IsCollab() {
		s.notFound(w, r)
		return
	}
	amount, ok := parsePrice(r.PostFormValue("amount"))
	if !ok || amount <= 0 {
		s.renderError(w, r, http.StatusBadRequest, "Escribe un importe válido, por ejemplo 120 o 85,50.")
		return
	}
	note := strings.TrimSpace(r.PostFormValue("note"))
	if utf8.RuneCountInString(note) > 200 {
		note = string([]rune(note)[:200])
	}
	if err := s.store.AddPayout(u.ID, amount, note); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "pago")
}

func (s *Server) handleDeletePayout(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return
	}
	if _, err := s.store.GetPayout(id); err != nil {
		s.notFound(w, r)
		return
	}
	if err := s.store.DeletePayout(id); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "cobro", "Borró un pago a un colaborador")
	redirect(w, r, "/admin/colaboradores?ok=pago-borrado")
}

// collabSalesCSV escribe las ventas de los vídeos de un colaborador con su parte.
func (s *Server) collabSalesCSV(w http.ResponseWriter, r *http.Request, u *store.User, names bool) {
	shares, err := s.store.CollabShares(u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ids := make([]string, 0, len(shares))
	for id := range shares {
		ids = append(ids, id)
	}
	sales, err := s.store.SalesOf(ids)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var rows [][]string
	for _, sl := range sales {
		buyer := sl.Username
		if !names {
			buyer = maskName(buyer)
		}
		pct := shares[sl.VideoID]
		rows = append(rows, []string{sl.CreatedAt.In(s.cfg.Location).Format("02/01/2006 15:04"), sl.Title, buyer,
			euros(sl.PriceCents), strconv.Itoa(pct), euros(share(sl.PriceCents, pct))})
	}
	payouts, err := s.store.Payouts(u.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, p := range payouts {
		rows = append(rows, []string{p.CreatedAt.In(s.cfg.Location).Format("02/01/2006 15:04"), "Pago recibido" + noteSuffix(p.Note), "", "", "", "-" + euros(p.AmountCents)})
	}
	writeCSV(w, "ventas-"+u.Username+".csv", []string{"Fecha", "Vídeo", "Comprador", "Precio (€)", "Porcentaje", "Su parte (€)"}, rows)
}

func noteSuffix(n string) string {
	if n == "" {
		return ""
	}
	return " · " + n
}

func (s *Server) handleCollabCSV(w http.ResponseWriter, r *http.Request) {
	s.collabSalesCSV(w, r, sessionFrom(r).User, s.collabShowsNames())
}

func (s *Server) handleAdminCollabCSV(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if !u.IsCollab() {
		s.notFound(w, r)
		return
	}
	s.collabSalesCSV(w, r, u, true)
}
