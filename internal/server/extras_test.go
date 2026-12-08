package server

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		in, out string
		ok      bool
	}{
		{"", "", true},
		{"+34 600 123 456", "34600123456", true},
		{"0034-600-123-456", "34600123456", true},
		{"612345678", "34612345678", true},         // móvil español sin prefijo
		{"(+1) 415.555.0100", "14155550100", true}, // prefijo de otro país
		{"600 12a 456", "", false},
		{"12345", "", false},
		{"+34 600 + 123", "", false},
	}
	for _, c := range cases {
		got, ok := normalizePhone(c.in)
		if got != c.out || ok != c.ok {
			t.Errorf("normalizePhone(%q) = %q, %v; quiero %q, %v", c.in, got, ok, c.out, c.ok)
		}
	}
	if got := prettyPhone("34600123456"); got != "+34 600 123 456" {
		t.Errorf("prettyPhone = %q", got)
	}
	if got := waLink("34600123456", "Hola, ¿qué tal?"); got != "https://wa.me/34600123456?text=Hola%2C%20%C2%BFqu%C3%A9%20tal%3F" {
		t.Errorf("waLink = %q", got)
	}
}

func TestSegLimiter(t *testing.T) {
	l := newSegLimiter(3, time.Second)
	now := time.Now()
	for i := 0; i < 3; i++ {
		if !l.allow("a", now) {
			t.Fatalf("petición %d rechazada dentro de la ráfaga", i)
		}
	}
	if l.allow("a", now) {
		t.Fatal("debería frenar al agotar la ráfaga")
	}
	if !l.allow("b", now) {
		t.Fatal("cada sesión tiene su propio límite")
	}
	if !l.allow("a", now.Add(1100*time.Millisecond)) {
		t.Fatal("debería recuperar una petición por segundo")
	}
}

func TestWhatsAppRenewal(t *testing.T) {
	e := newEnv(t)
	a := e.client()
	e.login(a, "admin", "admin-secreto-1")
	tok := e.csrf(a, "/admin/ajustes")

	res, _ := a.PostForm(e.srv.URL+"/admin/ajustes", url.Values{"csrf": {tok}, "site": {"Mi web"}, "whatsapp": {"no es un número"}})
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("un número no válido debería rechazarse: %d", res.StatusCode)
	}
	res, _ = a.PostForm(e.srv.URL+"/admin/ajustes", url.Values{"csrf": {tok}, "site": {"Mi web"}, "whatsapp": {"+34 600 111 222"}})
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("guardar WhatsApp: %d", res.StatusCode)
	}
	_, body := e.get(e.client(), "/login")
	if !strings.Contains(body, "https://wa.me/34600111222?text=") {
		t.Fatal("el login debería ofrecer escribir por WhatsApp")
	}

	// Alta con WhatsApp: el botón de envío abre el chat de esa persona con los datos.
	tok = e.csrf(a, "/admin")
	res, _ = a.PostForm(e.srv.URL+"/admin/users", url.Values{"csrf": {tok}, "username": {"nora"}, "password": {"clave-nora-1"}, "months": {"1"}, "phone": {"611 222 333"}})
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(raw), "https://wa.me/34611222333?text=") || !strings.Contains(string(raw), "clave-nora-1") {
		t.Fatal("la página de credenciales debería enlazar al WhatsApp del suscriptor")
	}

	// A 5 días de caducar, el suscriptor ve el aviso con el botón de renovar.
	*e.now = e.now.Add(26 * 24 * time.Hour)
	c := e.client()
	e.login(c, "nora", "clave-nora-1")
	_, body = e.get(c, "/")
	if !strings.Contains(body, "Tu suscripción finaliza en") || !strings.Contains(body, "soy%20nora") {
		t.Fatal("la galería debería avisar de la renovación con el mensaje de WhatsApp ya escrito")
	}
	// Y en el panel aparece el botón para avisarle.
	a = e.client()
	e.login(a, "admin", "admin-secreto-1")
	_, body = e.get(a, "/admin")
	if !strings.Contains(body, "Avisar por WhatsApp") {
		t.Fatal("el panel debería ofrecer avisar por WhatsApp a quien caduca pronto")
	}
}

func TestMediaNotOpenableDirectly(t *testing.T) {
	e := newEnv(t)
	e.readyVideo("0123456789abcdef")
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	for _, p := range []string{"/key/0123456789abcdef", "/media/0123456789abcdef/master.m3u8", "/thumb/0123456789abcdef"} {
		res, _ := e.get(c, p, "Sec-Fetch-Dest", "document", "Sec-Fetch-Site", "none")
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s abierto como página: %d, quiero 403", p, res.StatusCode)
		}
	}
	tk, _ := e.ticket(c, "0123456789abcdef")
	res, _ := e.get(c, "/key/0123456789abcdef", "X-Play-Ticket", tk, "Sec-Fetch-Dest", "empty", "Sec-Fetch-Site", "same-origin")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("el reproductor debe poder pedir la clave: %d", res.StatusCode)
	}
}

func TestPlayerShowsMoreVideos(t *testing.T) {
	e := newEnv(t)
	e.readyVideo("0123456789abcdef")
	e.st.CreateVideo("fedcba9876543210", "Otro vídeo", "", "b.mp4")
	e.st.SetVideoProcessing("fedcba9876543210")
	e.st.SetVideoReady("fedcba9876543210", 30)
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	_, body := e.get(c, "/v/0123456789abcdef")
	if !strings.Contains(body, "Más vídeos") || !strings.Contains(body, "/v/fedcba9876543210") {
		t.Fatal("el reproductor debería listar los demás vídeos")
	}
	if !strings.Contains(body, "protect.js") {
		t.Fatal("las páginas del suscriptor deben cargar la protección")
	}
}

func TestAppManifest(t *testing.T) {
	e := newEnv(t)
	res, body := e.get(e.client(), "/manifest.webmanifest")
	if res.StatusCode != 200 || !strings.Contains(body, `"display":"standalone"`) || !strings.Contains(body, `"name":"Test"`) {
		t.Fatalf("manifiesto: %d %s", res.StatusCode, body)
	}
	res, body = e.get(e.client(), "/icon-192.png")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(body, "\x89PNG") {
		t.Fatalf("icono: %d", res.StatusCode)
	}
}

func TestWatermarkShowsPhone(t *testing.T) {
	e := newEnv(t)
	e.readyVideo("0123456789abcdef")
	u, _ := e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	e.st.SetPhone(u.ID, "34611222333")
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	_, body := e.get(c, "/v/0123456789abcdef")
	if !strings.Contains(body, `data-wm="&#43;34 611 222 333 · `) {
		t.Fatal("la marca de agua debería llevar el teléfono completo del suscriptor")
	}
}

func TestOriginBehindProxyWithoutPort(t *testing.T) {
	e := newEnv(t)
	// nginx con «proxy_set_header Host $host» reenvía el dominio sin el puerto.
	req, _ := http.NewRequest("POST", e.srv.URL+"/login", strings.NewReader("username=admin&password=admin-secreto-1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = "markcontent.example.org"
	req.Header.Set("Origin", "http://markcontent.example.org:9098")
	res, err := e.client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == http.StatusForbidden {
		t.Fatal("el mismo dominio con otro puerto no debe rechazarse")
	}
	req2, _ := http.NewRequest("POST", e.srv.URL+"/login", strings.NewReader("username=admin&password=x"))
	req2.Host = "markcontent.example.org"
	req2.Header.Set("Origin", "http://otra-web.example.com")
	if res, _ := e.client().Do(req2); res.StatusCode != http.StatusForbidden {
		t.Fatalf("otra web sí debe rechazarse: %d", res.StatusCode)
	}
	if hostOnly("[::1]:9098") != "::1" || hostOnly("a.b:80") != "a.b" || hostOnly("a.b") != "a.b" {
		t.Fatal("hostOnly")
	}
}
