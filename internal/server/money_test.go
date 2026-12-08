package server

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestIncome(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	a, tok := adminClient(e)

	// Precios de la tarifa.
	res, _ := a.PostForm(e.srv.URL+"/admin/ingresos/precios", url.Values{"csrf": {tok}, "price_1": {"10"}, "price_3": {"25,50"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("guardar precios: %d", res.StatusCode)
	}
	// Alta con el precio de la tarifa, renovación con otro importe y una cortesía.
	a.PostForm(e.srv.URL+"/admin/users", url.Values{"csrf": {tok}, "username": {"marta.r"}, "password": {"clave-marta-1"}, "months": {"3"}})
	u, _ := e.st.GetUserByUsername("marta.r")
	a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/extend", url.Values{"csrf": {tok}, "months": {"1"}, "amount": {"8"}})
	a.PostForm(e.srv.URL+"/admin/users", url.Values{"csrf": {tok}, "username": {"gratis"}, "password": {"clave-gratis-1"}, "months": {"1"}, "amount": {"0"}})
	// Cobro manual.
	a.PostForm(e.srv.URL+"/admin/ingresos", url.Values{"csrf": {tok}, "amount": {"5"}, "note": {"=propina"}})

	pays, _ := e.st.ListPayments()
	if len(pays) != 3 {
		t.Fatalf("cobros anotados: %d", len(pays))
	}
	_, body := e.get(a, "/admin/ingresos")
	if !strings.Contains(body, "38,50 €") { // 25,50 + 8 + 5
		t.Fatal("el total del mes debería ser 38,50 €")
	}
	if _, body := e.get(a, "/admin"); !strings.Contains(body, "38,50 €") {
		t.Fatal("el panel debería mostrar los ingresos del mes")
	}

	res, csv := e.get(a, "/admin/ingresos.csv")
	if res.StatusCode != 200 || !strings.HasPrefix(csv, "\xEF\xBB\xBF") || !strings.Contains(csv, "=propina") || !strings.Contains(csv, "25,50") {
		t.Fatalf("CSV: %d %q", res.StatusCode, csv)
	}

	// Borrar un cobro.
	res, _ = a.PostForm(e.srv.URL+"/admin/ingresos/"+itoa(pays[0].ID)+"/delete", url.Values{"csrf": {tok}})
	res.Body.Close()
	if pays2, _ := e.st.ListPayments(); len(pays2) != 2 {
		t.Fatalf("tras borrar: %d", len(pays2))
	}

	// Un suscriptor no ve los ingresos.
	c := e.client()
	e.login(c, "marta.r", "clave-marta-1")
	if res, _ := e.get(c, "/admin/ingresos"); res.StatusCode == 200 {
		t.Fatal("un suscriptor no debería ver ingresos")
	}
}

func TestViewsCounted(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	e.get(c, "/v/"+vid)
	e.get(c, "/v/"+vid) // mismo día: una sola vista
	a, _ := adminClient(e)
	e.get(a, "/v/"+vid) // el administrador no cuenta

	stats, _ := e.st.ViewStats("2000-01-01")
	if st := stats[vid]; st.Views != 1 || st.People != 1 {
		t.Fatalf("vistas: %+v", st)
	}
	res, err := a.Get(e.srv.URL + "/admin/ingresos")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "Vídeos más vistos") {
		t.Fatal("faltan las estadísticas")
	}
}
