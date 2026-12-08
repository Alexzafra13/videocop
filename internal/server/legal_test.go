package server

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

func TestAgeGate(t *testing.T) {
	e := newEnv(t)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	_, body := e.get(c, "/login")
	if !strings.Contains(body, "Soy mayor de 18") || strings.Contains(body, `name="password"`) {
		t.Fatal("sin confirmar la edad debería verse el aviso, no el formulario")
	}
	res, err := c.PostForm(e.srv.URL+"/edad", url.Values{})
	if err != nil || res.Header.Get("Location") != "/login" {
		t.Fatalf("confirmar edad: %v %v", res, err)
	}
	if _, body := e.get(c, "/login"); !strings.Contains(body, `name="password"`) {
		t.Fatal("tras confirmar debería verse el formulario")
	}
	// Textos legales públicos, con plantilla y editables.
	if res, body := e.get(c, "/legal/condiciones"); res.StatusCode != 200 || !strings.Contains(body, "mayores de 18") {
		t.Fatal("condiciones por defecto")
	}
	a, tok := adminClient(e)
	res, _ = a.PostForm(e.srv.URL+"/admin/ajustes", url.Values{"csrf": {tok}, "site": {"Test"}, "legal_terms": {"Mis condiciones"}, "legal_privacy": {""}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("guardar ajustes: %d", res.StatusCode)
	}
	if _, body := e.get(c, "/legal/condiciones"); !strings.Contains(body, "Mis condiciones") {
		t.Fatal("deberían verse las condiciones propias")
	}
	if _, body := e.get(c, "/legal/privacidad"); !strings.Contains(body, "Agencia Española") {
		t.Fatal("privacidad vacía = plantilla")
	}
}
