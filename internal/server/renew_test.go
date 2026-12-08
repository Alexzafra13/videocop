package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRenewMessages(t *testing.T) {
	e := newEnv(t)
	e.st.SetSetting("price_1", "999")
	e.st.SetSetting("price_3", "2500")
	u, _ := e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 0, 2)) // caduca pronto
	e.st.SetPhone(u.ID, "34600123456")
	a, tok := adminClient(e)

	_, body := e.get(a, "/admin")
	if !strings.Contains(body, "Precios%3A%0A%C2%B7%201%20mes%3A%209%2C99%20%E2%82%AC") {
		t.Fatal("el aviso de renovación debería llevar los precios")
	}
	res, _ := a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/extend", url.Values{"csrf": {tok}, "months": {"1"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("renovar: %d", res.StatusCode)
	}
	_, body = e.get(a, res.Header.Get("Location"))
	if !strings.Contains(body, "Confirmar a lucas por WhatsApp") || !strings.Contains(body, "wa.me/34600123456") {
		t.Fatal("tras renovar debería salir el botón de confirmación")
	}
}

func TestIncomeChartAndReport(t *testing.T) {
	e := newEnv(t)
	u, _ := e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	loc := e.s.cfg.Location
	*e.now = time.Date(2026, 11, 15, 12, 0, 0, 0, loc)
	e.st.AddPayment(u.ID, u.Username, 1, 999, "")
	*e.now = time.Date(2026, 12, 3, 12, 0, 0, 0, loc)
	a, _ := adminClient(e)
	_, body := e.get(a, "/admin")
	if !strings.Contains(body, "Resumen de noviembre 2026") || !strings.Contains(body, "9,99 €") {
		t.Fatal("la primera semana del mes debería salir el resumen del mes pasado")
	}
	if _, body = e.get(a, "/admin/ingresos"); !strings.Contains(body, `class="chart"`) || !strings.Contains(body, "chart-subs") {
		t.Fatal("falta la gráfica de ingresos")
	}
	*e.now = time.Date(2026, 12, 10, 12, 0, 0, 0, loc)
	if _, body = e.get(a, "/admin"); strings.Contains(body, "Resumen de") {
		t.Fatal("pasada la primera semana ya no debería salir")
	}
}
