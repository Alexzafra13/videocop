package server

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"plataforma/internal/store"
)

// Ingresos: cobros de suscripciones (se anotan al crear o renovar una cuenta con
// el precio de su tarifa, o a mano), ventas sueltas y lo que corresponde a los
// colaboradores. Los pagos se siguen haciendo fuera de la web.

var plans = []int{1, 3, 6, 12}

func priceKey(months int) string { return "price_" + strconv.Itoa(months) }

// planPrice es el precio guardado en Ajustes para una duración (0 si no hay).
func (s *Server) planPrice(months int) int {
	n, _ := strconv.Atoi(s.store.GetSetting(priceKey(months), "0"))
	return n
}

type planPriceView struct {
	Months int
	Value  string // para el formulario: «9,99» o vacío
}

func (s *Server) planPrices() []planPriceView {
	out := make([]planPriceView, 0, len(plans))
	for _, m := range plans {
		v := ""
		if c := s.planPrice(m); c > 0 {
			v = strings.TrimSuffix(precio(c), " €")
		}
		out = append(out, planPriceView{Months: m, Value: v})
	}
	return out
}

// savePlanPrices guarda los precios de Ajustes; devuelve un problema si alguno no vale.
func (s *Server) savePlanPrices(r *http.Request) (string, error) {
	for _, m := range plans {
		in := strings.TrimSpace(r.PostFormValue(priceKey(m)))
		c := 0
		if in != "" {
			var ok bool
			if c, ok = parsePrice(in); !ok {
				return fmt.Sprintf("El precio de %s no es válido. Escríbelo como 9,99 o déjalo vacío.", plural(m, "mes", "meses")), nil
			}
		}
		if err := s.store.SetSetting(priceKey(m), strconv.Itoa(c)); err != nil {
			return "", err
		}
	}
	return "", nil
}

// chargedAmount lee el importe cobrado de un formulario: vacío = precio de la tarifa.
func (s *Server) chargedAmount(r *http.Request, months int) (int, bool) {
	in := strings.TrimSpace(r.PostFormValue("amount"))
	if in == "" {
		return s.planPrice(months), true
	}
	if strings.Trim(in, "0,.€ ") == "" {
		return 0, true // cortesía
	}
	return parsePrice(in)
}

// ---------- página de ingresos ----------

type monthRow struct {
	Key     string // 2026-12
	Label   string // diciembre 2026
	Subs    int
	Sales   int
	Collab  int
	Total   int
	Net     int
	Count   int // cobros y ventas (solo en monthTotals)
	Current bool
}

type movement struct {
	At        time.Time
	Kind      string // "sub", "venta" o "manual"
	Who       string
	Concept   string
	Amount    int
	PaymentID int64
}

func (s *Server) monthKey(t time.Time) string { return t.In(s.cfg.Location).Format("2006-01") }

func (s *Server) monthLabel(key string) string {
	t, err := time.Parse("2006-01", key)
	if err != nil {
		return key
	}
	return mesesLargos[t.Month()-1] + " " + strconv.Itoa(t.Year())
}

// collabCut es lo que corresponde a los colaboradores de una venta.
func collabCut(price int, cs []store.Collab) int {
	n := 0
	for _, c := range cs {
		n += share(price, c.Share)
	}
	return n
}

func (s *Server) loadMoney() ([]store.Payment, []store.Sale, map[string][]store.Collab, error) {
	pays, err := s.store.ListPayments()
	if err != nil {
		return nil, nil, nil, err
	}
	sales, err := s.store.AllSales()
	if err != nil {
		return nil, nil, nil, err
	}
	collabs, err := s.store.VideoCollaborators()
	if err != nil {
		return nil, nil, nil, err
	}
	return pays, sales, collabs, nil
}

func (s *Server) movements(pays []store.Payment, sales []store.Sale) []movement {
	var out []movement
	for _, p := range pays {
		kind, concept := "sub", "Suscripción · "+plural(p.Months, "mes", "meses")
		if p.Months == 0 {
			kind, concept = "manual", "Cobro anotado a mano"
		}
		if p.Note != "" {
			concept += " · " + p.Note
		}
		out = append(out, movement{At: p.CreatedAt, Kind: kind, Who: p.Username, Concept: concept, Amount: p.AmountCents, PaymentID: p.ID})
	}
	for _, sl := range sales {
		out = append(out, movement{At: sl.CreatedAt, Kind: "venta", Who: sl.Username, Concept: "Compra de «" + sl.Title + "»", Amount: sl.PriceCents})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

var moneyNotices = map[string]string{
	"anotado": "Cobro anotado.",
	"borrado": "Cobro eliminado.",
	"precios": "Precios guardados.",
}

func (s *Server) handleIncome(w http.ResponseWriter, r *http.Request) {
	pays, sales, collabs, err := s.loadMoney()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	now := s.store.Now().In(s.cfg.Location)
	// Los últimos 12 meses, el actual primero.
	rows := make([]*monthRow, 12)
	byKey := map[string]*monthRow{}
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, s.cfg.Location)
	for i := range rows {
		k := first.AddDate(0, -i, 0).Format("2006-01")
		rows[i] = &monthRow{Key: k, Label: s.monthLabel(k), Current: i == 0}
		byKey[k] = rows[i]
	}
	var year monthRow
	for _, p := range pays {
		if m := byKey[s.monthKey(p.CreatedAt)]; m != nil {
			m.Subs += p.AmountCents
		}
	}
	for _, sl := range sales {
		if m := byKey[s.monthKey(sl.CreatedAt)]; m != nil {
			m.Sales += sl.PriceCents
			m.Collab += collabCut(sl.PriceCents, collabs[sl.VideoID])
		}
	}
	for _, m := range rows {
		m.Total = m.Subs + m.Sales
		m.Net = m.Total - m.Collab
		year.Subs += m.Subs
		year.Sales += m.Sales
		year.Collab += m.Collab
		year.Total += m.Total
		year.Net += m.Net
	}

	sel := r.URL.Query().Get("mes")
	if byKey[sel] == nil {
		sel = rows[0].Key
	}
	var detail []movement
	for _, mv := range s.movements(pays, sales) {
		if s.monthKey(mv.At) == sel {
			detail = append(detail, mv)
		}
	}
	subs, err := s.store.ListSubscribers()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	stats, err := s.videoStats()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "income.html", http.StatusOK, map[string]any{
		"Months":    rows,
		"Year":      year,
		"Selected":  byKey[sel],
		"Movements": detail,
		"Accounts":  subs,
		"Prices":    s.planPrices(),
		"NoPrices":  s.planPrice(1)+s.planPrice(3)+s.planPrice(6)+s.planPrice(12) == 0,
		"Notice":    moneyNotices[r.URL.Query().Get("ok")],
		"Stats":     stats,
		"Chart":     incomeChart(rows, sel),
	})
}

func (s *Server) handleAddPayment(w http.ResponseWriter, r *http.Request) {
	amount, ok := parsePrice(r.PostFormValue("amount"))
	if !ok {
		s.renderError(w, r, http.StatusBadRequest, "Escribe un importe válido, por ejemplo 19,99.")
		return
	}
	note := strings.TrimSpace(r.PostFormValue("note"))
	if utf8.RuneCountInString(note) > 200 {
		note = string([]rune(note)[:200])
	}
	var uid int64
	who := strings.TrimSpace(r.PostFormValue("who"))
	if id, err := strconv.ParseInt(r.PostFormValue("user"), 10, 64); err == nil && id > 0 {
		if u, err := s.store.GetUser(id); err == nil && !u.IsAdmin {
			uid, who = u.ID, u.Username
		}
	}
	if utf8.RuneCountInString(who) > 64 {
		who = string([]rune(who)[:64])
	}
	if err := s.store.AddPayment(uid, who, 0, amount, note); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "cobro", "Anotó un cobro de "+precio(amount)+noteSuffix(who))
	redirect(w, r, "/admin/ingresos?ok=anotado")
}

func (s *Server) handleDeletePayment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return
	}
	if err := s.store.DeletePayment(id); err != nil {
		if isNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.serverError(w, r, err)
		return
	}
	back := "/admin/ingresos?ok=borrado"
	if m := r.PostFormValue("mes"); len(m) == 7 {
		back += "&mes=" + m
	}
	s.audit(r, "cobro", "Borró un cobro anotado")
	redirect(w, r, back)
}

func (s *Server) handlePrices(w http.ResponseWriter, r *http.Request) {
	problem, err := s.savePlanPrices(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if problem != "" {
		s.renderError(w, r, http.StatusBadRequest, problem)
		return
	}
	s.audit(r, "cobro", "Cambió los precios de la suscripción")
	redirect(w, r, "/admin/ingresos?ok=precios")
}

// ---------- exportar a Excel (CSV) ----------

// writeCSV envía un CSV que Excel abre bien en español: UTF-8 con BOM y «;».
func writeCSV(w http.ResponseWriter, name string, header []string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write(header)
	for _, row := range rows {
		for i, c := range row {
			// Evita que Excel interprete un texto como fórmula.
			if c != "" && strings.ContainsRune("=+-@", rune(c[0])) && !isNumber(c) {
				row[i] = "'" + c
			}
		}
		cw.Write(row)
	}
	cw.Flush()
}

func isNumber(c string) bool {
	_, err := strconv.ParseFloat(strings.ReplaceAll(strings.ReplaceAll(c, ".", ""), ",", "."), 64)
	return err == nil
}

func euros(cents int) string { return strings.TrimSuffix(precio(cents), " €") }

func (s *Server) handleIncomeCSV(w http.ResponseWriter, r *http.Request) {
	pays, sales, _, err := s.loadMoney()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var rows [][]string
	for _, mv := range s.movements(pays, sales) {
		kind := map[string]string{"sub": "Suscripción", "venta": "Venta suelta", "manual": "Otro cobro"}[mv.Kind]
		rows = append(rows, []string{mv.At.In(s.cfg.Location).Format("02/01/2006 15:04"), kind, mv.Who, mv.Concept, euros(mv.Amount)})
	}
	writeCSV(w, "ingresos.csv", []string{"Fecha", "Tipo", "Cuenta", "Concepto", "Importe (€)"}, rows)
}

// monthIncome suma lo cobrado este mes (suscripciones y ventas).
func (s *Server) monthIncome() (int, error) {
	m, err := s.monthTotals(s.monthKey(s.store.Now()))
	if err != nil {
		return 0, err
	}
	return m.Total, nil
}

// monthTotals: lo cobrado en un mes («2006-01»), por tipo, y lo de los colaboradores.
func (s *Server) monthTotals(key string) (*monthRow, error) {
	pays, sales, collabs, err := s.loadMoney()
	if err != nil {
		return nil, err
	}
	m := &monthRow{Key: key, Label: s.monthLabel(key)}
	for _, p := range pays {
		if s.monthKey(p.CreatedAt) == key {
			m.Subs += p.AmountCents
			m.Count++
		}
	}
	for _, sl := range sales {
		if s.monthKey(sl.CreatedAt) == key {
			m.Sales += sl.PriceCents
			m.Collab += collabCut(sl.PriceCents, collabs[sl.VideoID])
			m.Count++
		}
	}
	m.Total = m.Subs + m.Sales
	m.Net = m.Total - m.Collab
	return m, nil
}

// lastMonthReport: el resumen del mes pasado, que sale en el panel la primera semana de cada mes.
func (s *Server) lastMonthReport() (*monthRow, error) {
	now := s.store.Now().In(s.cfg.Location)
	if now.Day() > 7 {
		return nil, nil
	}
	prev := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, s.cfg.Location).AddDate(0, -1, 0)
	m, err := s.monthTotals(prev.Format("2006-01"))
	if err != nil || m.Count == 0 {
		return nil, err
	}
	return m, nil
}
