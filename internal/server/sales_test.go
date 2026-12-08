package server

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"plataforma/internal/store"
)

func TestPriceParsing(t *testing.T) {
	ok := map[string]int{"9,99": 999, "9.99": 999, "10": 1000, "10 €": 1000, "4,5": 450, " 0,99 ": 99}
	for in, want := range ok {
		if got, valid := parsePrice(in); !valid || got != want {
			t.Errorf("parsePrice(%q) = %d %v, quiero %d", in, got, valid, want)
		}
	}
	for _, in := range []string{"", "0", "abc", "9,999", "-3", "9,", "1.2.3", "999999"} {
		if _, valid := parsePrice(in); valid {
			t.Errorf("parsePrice(%q) debería fallar", in)
		}
	}
	if precio(999) != "9,99 €" || precio(1000) != "10 €" || precio(405) != "4,05 €" {
		t.Error("formato de precio")
	}
	if s, ok := parseClock("1:30"); !ok || s != 90 {
		t.Errorf("parseClock 1:30 = %v", s)
	}
	if s, ok := parseClock("1:02:03"); !ok || s != 3723 {
		t.Errorf("parseClock 1:02:03 = %v", s)
	}
	if _, ok := parseClock("1:75"); ok {
		t.Error("1:75 no es válido")
	}
}

func adminClient(e *testEnv) (*http.Client, string) {
	a := e.client()
	e.login(a, "admin", "admin-secreto-1")
	return a, e.csrf(a, "/admin")
}

func TestSaleFlow(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0)) // suscriptor
	a, tok := adminClient(e)

	// El administrador lo pone solo a la venta por 9,99 €.
	res, _ := a.PostForm(e.srv.URL+"/admin/videos/"+vid, url.Values{"csrf": {tok}, "title": {"Exclusivo"},
		"access": {"buy"}, "price": {"9,99"}, "preview_len": {"8"}, "preview_start": {"0:05"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("guardar venta: %d", res.StatusCode)
	}
	v, _ := e.st.GetVideo(vid)
	if v.Access != store.AccessBuy || v.PriceCents != 999 || v.PreviewStart != 5 || v.PreviewLen != 8 {
		t.Fatalf("vídeo: %+v", v)
	}

	// Aunque esté suscrito, sin comprarlo lo ve bloqueado.
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	_, body := e.get(c, "/v/"+vid)
	if !strings.Contains(body, "Contenido de compra individual") || !strings.Contains(body, "9,99 €") || strings.Contains(body, "data-pt=") {
		t.Fatal("debería verse bloqueado, con el precio y sin ticket")
	}
	if _, body := e.get(c, "/"); !strings.Contains(body, `class="badge-lock"`) {
		t.Fatal("la galería debería marcarlo con candado")
	}

	// El administrador le da la compra.
	u, _ := e.st.GetUserByUsername("lucas")
	res, _ = a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/purchases", url.Values{"csrf": {tok}, "video": {vid}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("añadir compra: %d", res.StatusCode)
	}
	_, body = e.get(c, "/v/"+vid)
	if !strings.Contains(body, "Has comprado este vídeo") {
		t.Fatal("tras comprarlo debería poder verlo")
	}
	tk, _ := e.ticket(c, vid)
	if res, _ := e.get(c, "/key/"+vid, "X-Play-Ticket", tk); res.StatusCode != 200 {
		t.Fatalf("clave del vídeo comprado: %d", res.StatusCode)
	}

	// Retirada la compra, se corta aunque la página siga abierta.
	a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/purchases/remove", url.Values{"csrf": {tok}, "video": {vid}})
	if res, _ := e.get(c, "/key/"+vid, "X-Play-Ticket", tk); res.StatusCode != http.StatusForbidden {
		t.Fatalf("clave tras retirar la compra: %d", res.StatusCode)
	}
}

func TestPurchaseOnlyAccount(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	e.readyVideo("fedcba9876543210")
	e.st.UpdateVideoSale(vid, store.AccessBoth, 1500)
	a, tok := adminClient(e)

	// Alta sin suscripción.
	res, _ := a.PostForm(e.srv.URL+"/admin/users", url.Values{"csrf": {tok}, "username": {"comprador"}, "password": {"clave-comprador"}, "months": {"0"}})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("alta de solo compras: %d", res.StatusCode)
	}
	u, _ := e.st.GetUserByUsername("comprador")
	if !u.PurchaseOnly() {
		t.Fatal("debería ser de solo compras")
	}
	if _, body := e.get(a, "/admin"); !strings.Contains(body, "Solo compras") {
		t.Fatal("el panel debería mostrarla como de solo compras")
	}

	c := e.client()
	if res := e.login(c, "comprador", "clave-comprador"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("debería poder entrar: %d", res.StatusCode)
	}
	// «Ambos»: puede comprarlo; el de solo suscripción, no.
	_, body := e.get(c, "/v/"+vid)
	if !strings.Contains(body, "Comprar · 15 €") && !strings.Contains(body, "15 €") {
		t.Fatal("debería ofrecer la compra")
	}
	_, body = e.get(c, "/v/fedcba9876543210")
	if !strings.Contains(body, "Contenido exclusivo para suscriptores") || strings.Contains(body, "Comprar ·") {
		t.Fatal("el de suscripción no se puede comprar suelto")
	}
	e.st.AddPurchase(u.ID, vid)
	if _, body := e.get(c, "/v/"+vid); !strings.Contains(body, "data-pt=") {
		t.Fatal("con la compra debería reproducirse")
	}
	if _, body := e.get(c, "/"); !strings.Contains(body, "Comprado") {
		t.Fatal("la galería debería marcarlo como comprado")
	}

	// Un suscriptor ve «Ambos» sin comprarlo.
	e.st.CreateUser("sub", "clave-sub-111", false, e.now.AddDate(0, 1, 0))
	s := e.client()
	e.login(s, "sub", "clave-sub-111")
	if _, body := e.get(s, "/v/"+vid); !strings.Contains(body, "data-pt=") {
		t.Fatal("con suscripción, «Ambos» se ve sin comprar")
	}
}

func TestPreviewServed(t *testing.T) {
	e, c := ticketEnv(t)
	if res, _ := e.get(c, "/preview/"+vid); res.StatusCode != http.StatusNotFound {
		t.Fatalf("sin vista previa generada: %d", res.StatusCode)
	}
	os.WriteFile(e.worker.PreviewPath(vid), []byte("mp4"), 0o644)
	e.st.SetPreviewReady(vid, true)
	res, body := e.get(c, "/preview/"+vid)
	if res.StatusCode != 200 || body != "mp4" || res.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("vista previa: %d %q", res.StatusCode, body)
	}
	if res, _ := e.get(c, "/preview/"+vid, "Sec-Fetch-Dest", "document"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("la vista previa tampoco se abre como página: %d", res.StatusCode)
	}
	if res, _ := e.get(e.client(), "/preview/"+vid); res.StatusCode != http.StatusForbidden {
		t.Fatalf("sin sesión no hay vista previa: %d", res.StatusCode)
	}
}
