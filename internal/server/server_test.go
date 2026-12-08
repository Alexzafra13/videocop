package server

import (
	"bytes"
	"encoding/base64"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"plataforma/internal/config"
	"plataforma/internal/store"
	"plataforma/internal/transcode"
)

type testEnv struct {
	t      *testing.T
	srv    *httptest.Server
	st     *store.Store
	worker *transcode.Worker
	now    *time.Time
	dir    string
	s      *Server
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	return newEnvWith(t, true)
}

func newEnvWith(t *testing.T, withAdmin bool) *testEnv {
	t.Helper()
	dir := t.TempDir()
	if err := transcode.PrepareDirs(dir); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	st.SetClock(func() time.Time { return now })
	cfg := config.Config{
		DataDir: dir, SiteName: "Test", CookieSecure: "auto", TrustProxy: "auto", Location: time.UTC,
		MaxUploadSize: 10 << 20, FFmpegPreset: "veryfast", SessionTTL: 24 * time.Hour,
	}
	if withAdmin {
		if _, err := st.CreateUser("admin", "admin-secreto-1", true, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := transcode.New(st, dir, cfg.FFmpegPreset, true, log)
	s, err := New(cfg, st, w, log)
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(func() { hs.Close(); st.Close() })
	return &testEnv{t: t, srv: hs, st: st, worker: w, now: &now, dir: dir, s: s}
}

func (e *testEnv) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	// Ya ha confirmado ser mayor de edad (el aviso se prueba en TestAgeGate).
	u, _ := url.Parse(e.srv.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: ageCookie, Value: "1", Path: "/"}})
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (e *testEnv) login(c *http.Client, user, pass string) *http.Response {
	e.t.Helper()
	res, err := c.PostForm(e.srv.URL+"/login", url.Values{"username": {user}, "password": {pass}})
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func (e *testEnv) get(c *http.Client, path string, hdr ...string) (*http.Response, string) {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, string(b)
}

var ticketRe = regexp.MustCompile(`data-pt="([^"]+)" data-pk="([^"]+)"`)

// ticket abre la página del vídeo y devuelve el ticket de reproducción y su máscara.
func (e *testEnv) ticket(c *http.Client, id string) (string, []byte) {
	e.t.Helper()
	_, body := e.get(c, "/v/"+id)
	m := ticketRe.FindStringSubmatch(body)
	if m == nil {
		e.t.Fatalf("la página del vídeo no trae ticket")
	}
	raw, err1 := base64.RawURLEncoding.DecodeString(m[1])
	mixed, err2 := base64.RawURLEncoding.DecodeString(m[2])
	if err1 != nil || err2 != nil || len(raw) != 16 || len(mixed) != 16 {
		e.t.Fatalf("ticket mal formado: %q %q", m[1], m[2])
	}
	mask := make([]byte, 16)
	for i := range mask {
		mask[i] = mixed[i] ^ raw[15-i]
	}
	return m[1], mask
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func (e *testEnv) csrf(c *http.Client, path string) string {
	e.t.Helper()
	_, body := e.get(c, path)
	m := csrfRe.FindStringSubmatch(body)
	if m == nil {
		e.t.Fatalf("no hay token CSRF en %s", path)
	}
	return m[1]
}

// readyVideo crea un vídeo publicado con archivos HLS falsos.
func (e *testEnv) readyVideo(id string) {
	e.t.Helper()
	if _, err := e.st.CreateVideo(id, "Vídeo de prueba", "", "a.mp4"); err != nil {
		e.t.Fatal(err)
	}
	e.st.SetVideoProcessing(id)
	e.st.SetVideoReady(id, 61)
	dir := e.worker.HLSDir(id)
	os.MkdirAll(filepath.Join(dir, "v0"), 0o755)
	os.WriteFile(filepath.Join(dir, "master.m3u8"), []byte("#EXTM3U\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "v0", "index.m3u8"), []byte("#EXTM3U\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "v0", "seg_00000.ts"), []byte("cifrado"), 0o644)
}

func TestLoginRequired(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	res, _ := e.get(c, "/")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("sin sesión debería redirigir a /login: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = e.get(c, "/key/0123456789abcdef")
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("la clave sin sesión debería dar 403, da %d", res.StatusCode)
	}
}

func TestLoginAndGallery(t *testing.T) {
	e := newEnv(t)
	e.st.CreateUser("lucas", "secreto123", false, e.now.AddDate(0, 1, 0))
	e.readyVideo("0123456789abcdef")
	c := e.client()

	if res := e.login(c, "lucas", "mala"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("contraseña mala: %d", res.StatusCode)
	}
	if res := e.login(c, "lucas", "secreto123"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login: %d", res.StatusCode)
	}
	res, body := e.get(c, "/")
	if res.StatusCode != 200 || !strings.Contains(body, "Vídeo de prueba") {
		t.Fatalf("galería: %d", res.StatusCode)
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("falta la CSP")
	}
	res, body = e.get(c, "/v/0123456789abcdef")
	if res.StatusCode != 200 || !strings.Contains(body, `data-wm="lucas · `) {
		t.Fatalf("reproductor sin marca de agua: %d", res.StatusCode)
	}
}

func TestSingleSessionKicksOldDevice(t *testing.T) {
	e := newEnv(t)
	e.st.CreateUser("lucas", "secreto123", false, e.now.AddDate(0, 1, 0))
	a, b := e.client(), e.client()
	e.login(a, "lucas", "secreto123")
	e.login(b, "lucas", "secreto123")
	res, _ := e.get(a, "/")
	if res.Header.Get("Location") != "/login?cerrada=1" {
		t.Fatalf("el primer dispositivo debería perder la sesión: %s", res.Header.Get("Location"))
	}
	if res, _ := e.get(b, "/"); res.StatusCode != 200 {
		t.Fatalf("el segundo dispositivo debería seguir dentro: %d", res.StatusCode)
	}
}

func TestExpiredAccess(t *testing.T) {
	e := newEnv(t)
	e.readyVideo("0123456789abcdef")
	// Con la suscripción caducada se puede entrar (por sus compras), pero no ver
	// lo que solo está en la suscripción.
	e.st.CreateUser("viejo", "secreto123", false, e.now.Add(-time.Hour))
	c := e.client()
	if res := e.login(c, "viejo", "secreto123"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("una cuenta caducada puede entrar: %d", res.StatusCode)
	}
	_, body := e.get(c, "/v/0123456789abcdef")
	if !strings.Contains(body, "Contenido exclusivo para suscriptores") || strings.Contains(body, "data-pt=") {
		t.Fatal("sin suscripción, el vídeo debería salir bloqueado y sin ticket")
	}
	if _, body := e.get(c, "/"); !strings.Contains(body, "Tu suscripción ha finalizado") {
		t.Fatal("la galería debería avisar de que la suscripción ha finalizado")
	}

	// Caduca con la sesión abierta: el vídeo se corta.
	e.st.CreateUser("lucas", "secreto123", false, e.now.Add(time.Hour))
	e.login(c, "lucas", "secreto123")
	tk, _ := e.ticket(c, "0123456789abcdef")
	if res, _ := e.get(c, "/key/0123456789abcdef", "X-Play-Ticket", tk); res.StatusCode != 200 {
		t.Fatalf("clave con acceso vigente: %d", res.StatusCode)
	}
	*e.now = e.now.Add(90 * time.Minute)
	if res, _ := e.get(c, "/key/0123456789abcdef", "X-Play-Ticket", tk); res.StatusCode != http.StatusForbidden {
		t.Fatalf("clave tras caducar debería dar 403: %d", res.StatusCode)
	}
	if res, _ := e.get(c, "/media/0123456789abcdef/v0/seg_00000.ts", "X-Play-Ticket", tk); res.StatusCode != http.StatusForbidden {
		t.Fatalf("segmento tras caducar debería dar 403: %d", res.StatusCode)
	}

	// Una cuenta desactivada sí queda fuera.
	u, _ := e.st.GetUserByUsername("lucas")
	e.st.SetDisabled(u.ID, true)
	res, _ := e.get(c, "/")
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("una cuenta desactivada debería salir: %d", res.StatusCode)
	}
}

func TestMediaAccess(t *testing.T) {
	e := newEnv(t)
	e.st.CreateUser("lucas", "secreto123", false, e.now.AddDate(0, 1, 0))
	e.readyVideo("0123456789abcdef")
	c := e.client()
	e.login(c, "lucas", "secreto123")
	tk, mask := e.ticket(c, "0123456789abcdef")
	th := []string{"X-Play-Ticket", tk}

	res, body := e.get(c, "/media/0123456789abcdef/master.m3u8", th...)
	if res.StatusCode != 200 || body != "#EXTM3U\n" || res.Header.Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatalf("lista maestra: %d %q", res.StatusCode, body)
	}
	if res, _ := e.get(c, "/media/0123456789abcdef/v0/seg_00000.ts", th...); res.StatusCode != 200 {
		t.Fatalf("segmento: %d", res.StatusCode)
	}
	res, body = e.get(c, "/key/0123456789abcdef", th...)
	if res.StatusCode != 200 || len(body) != 16 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("clave: %d len=%d", res.StatusCode, len(body))
	}
	// La clave llega enmascarada: quitándole la máscara sale la de verdad.
	v, _ := e.st.GetVideo("0123456789abcdef")
	for i := range body {
		if body[i]^mask[i] != v.Key[i] {
			t.Fatalf("la clave desenmascarada no coincide")
		}
		if i == 15 && body == string(v.Key) {
			t.Fatalf("la clave no debería viajar tal cual")
		}
	}
	for _, p := range []string{
		"/media/0123456789abcdef/../../test.db",
		"/media/0123456789abcdef/v0/..%2f..%2fmaster.m3u8",
		"/media/0123456789abcdef/otra.txt",
		"/media/../0123456789abcdef/master.m3u8",
		"/key/0123456789abcdeg",
	} {
		if res, _ := e.get(c, p, th...); res.StatusCode == 200 {
			t.Errorf("%s no debería servirse", p)
		}
	}
	if res, _ := e.get(c, "/key/0123456789abcdef", "X-Play-Ticket", tk, "Sec-Fetch-Site", "cross-site"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("petición desde otra web debería dar 403: %d", res.StatusCode)
	}
}

func TestAdminProtection(t *testing.T) {
	e := newEnv(t)
	e.st.CreateUser("lucas", "secreto123", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "secreto123")
	if res, _ := e.get(c, "/admin"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("un suscriptor no debería ver el panel: %d", res.StatusCode)
	}

	a := e.client()
	if res := e.login(a, "admin", "admin-secreto-1"); res.Header.Get("Location") != "/admin" {
		t.Fatalf("el admin debería ir al panel: %s", res.Header.Get("Location"))
	}
	// Sin CSRF.
	res, err := a.PostForm(e.srv.URL+"/admin/users", url.Values{"username": {"nuevo"}, "password": {"secreto123"}, "months": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("sin CSRF debería dar 403: %d", res.StatusCode)
	}
	// Desde otra web.
	tok := e.csrf(a, "/admin")
	req, _ := http.NewRequest("POST", e.srv.URL+"/admin/users", strings.NewReader(url.Values{"csrf": {tok}, "username": {"nuevo"}, "password": {"secreto123"}, "months": {"1"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://malvado.example")
	res, _ = a.Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("origen ajeno debería dar 403: %d", res.StatusCode)
	}
}

func TestAdminCreateAndExtendUser(t *testing.T) {
	e := newEnv(t)
	a := e.client()
	e.login(a, "admin", "admin-secreto-1")
	tok := e.csrf(a, "/admin")

	res, err := a.PostForm(e.srv.URL+"/admin/users", url.Values{"csrf": {tok}, "username": {"marta.r"}, "password": {"clave-marta-1"}, "months": {"3"}})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "clave-marta-1") {
		t.Fatalf("crear cuenta: %d", res.StatusCode)
	}
	u, err := e.st.GetUserByUsername("marta.r")
	if err != nil {
		t.Fatal(err)
	}
	if want := e.now.AddDate(0, 3, 0); !u.ExpiresAt.Equal(want.Truncate(time.Second)) {
		t.Fatalf("caducidad = %v, se esperaba %v", u.ExpiresAt, want)
	}

	res, _ = a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/extend", url.Values{"csrf": {tok}, "months": {"1"}})
	res.Body.Close()
	u2, _ := e.st.GetUser(u.ID)
	if !u2.ExpiresAt.Equal(u.ExpiresAt.AddDate(0, 1, 0)) {
		t.Fatalf("ampliar: %v → %v", u.ExpiresAt, u2.ExpiresAt)
	}

	// El nuevo usuario puede entrar.
	c := e.client()
	if res := e.login(c, "marta.r", "clave-marta-1"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login de la cuenta creada: %d", res.StatusCode)
	}
}

func TestUpload(t *testing.T) {
	e := newEnv(t)
	a := e.client()
	e.login(a, "admin", "admin-secreto-1")
	tok := e.csrf(a, "/admin")

	build := func(csrf string) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		mw.WriteField("csrf", csrf)
		mw.WriteField("title", "Mi vídeo")
		mw.WriteField("description", "Descripción")
		fw, _ := mw.CreateFormFile("file", "clip.mp4")
		fw.Write(bytes.Repeat([]byte("x"), 1<<20))
		mw.Close()
		return &buf, mw.FormDataContentType()
	}

	body, ct := build("token-falso")
	res, _ := a.Post(e.srv.URL+"/admin/videos", ct, body)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("subida sin CSRF válido debería dar 403: %d", res.StatusCode)
	}

	body, ct = build(tok)
	res, _ = a.Post(e.srv.URL+"/admin/videos", ct, body)
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("subida: %d", res.StatusCode)
	}
	vids, _ := e.st.ListVideos(false, false)
	if len(vids) != 1 || vids[0].Title != "Mi vídeo" || vids[0].Status != store.StatusQueued {
		t.Fatalf("vídeos = %+v", vids)
	}
	st, err := os.Stat(e.worker.UploadPath(vids[0].ID))
	if err != nil || st.Size() != 1<<20 {
		t.Fatalf("archivo subido: %v", err)
	}
	// Un vídeo sin convertir no se puede ver.
	if res, _ := e.get(a, "/v/"+vids[0].ID); res.StatusCode != http.StatusNotFound {
		t.Fatalf("vídeo en cola no debería verse: %d", res.StatusCode)
	}
}

func TestBrowserFormOrigin(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	// Un navegador envía Origin con el propio host en los formularios del sitio.
	req, _ := http.NewRequest("POST", e.srv.URL+"/login", strings.NewReader("username=admin&password=admin-secreto-1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", e.srv.URL)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login desde el propio sitio: %d", res.StatusCode)
	}
	if res.Header.Get("Referrer-Policy") == "no-referrer" {
		t.Fatal("no-referrer hace que los navegadores envíen Origin: null y rompe los formularios")
	}
}

func TestSetExpiryDate(t *testing.T) {
	e := newEnv(t)
	u, _ := e.st.CreateUser("lucas", "secreto123", false, e.now.AddDate(0, 1, 0))
	a := e.client()
	e.login(a, "admin", "admin-secreto-1")
	tok := e.csrf(a, "/admin")
	res, err := a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/expiry", url.Values{"csrf": {tok}, "date": {"2027-02-10"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	_, body := e.get(a, "/admin")
	if !strings.Contains(body, "10 feb 2027") || strings.Contains(body, "11 feb 2027") {
		t.Fatal("la fecha elegida debe mostrarse tal cual (acceso hasta el final de ese día)")
	}
	u2, _ := e.st.GetUser(u.ID)
	if got := u2.ExpiresAt.UTC().Format("2006-01-02 15:04:05"); got != "2027-02-10 23:59:59" {
		t.Fatalf("fin del acceso = %s", got)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	var last int
	for i := 0; i < 12; i++ {
		last = e.login(c, "admin", "mala").StatusCode
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("tras muchos intentos debería bloquear: %d", last)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestFirstRunSetup(t *testing.T) {
	e := newEnvWith(t, false)
	c := e.client()
	for _, p := range []string{"/", "/login", "/admin"} {
		if res, _ := e.get(c, p); res.Header.Get("Location") != "/setup" {
			t.Fatalf("%s sin administrador debería ir al asistente: %s", p, res.Header.Get("Location"))
		}
	}
	res, body := e.get(c, "/setup")
	if res.StatusCode != 200 || !strings.Contains(body, "Configuración inicial") {
		t.Fatalf("asistente: %d", res.StatusCode)
	}
	// Contraseñas distintas.
	res, _ = c.PostForm(e.srv.URL+"/setup", url.Values{"site": {"Mi web"}, "username": {"yo"}, "password": {"una-clave-larga"}, "password2": {"otra-clave-larga"}})
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("contraseñas distintas deberían rechazarse: %d", res.StatusCode)
	}
	res, _ = c.PostForm(e.srv.URL+"/setup", url.Values{"site": {"Mi web"}, "username": {"jefa"}, "password": {"una-clave-larga"}, "password2": {"una-clave-larga"}})
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/admin" {
		t.Fatalf("asistente: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, body = e.get(c, "/admin")
	if res.StatusCode != 200 || !strings.Contains(body, "Mi web") {
		t.Fatalf("tras el asistente debería entrar al panel con el nombre elegido: %d", res.StatusCode)
	}
	// Nadie más puede repetir el asistente.
	other := e.client()
	res, _ = other.PostForm(e.srv.URL+"/setup", url.Values{"site": {"X"}, "username": {"intruso"}, "password": {"una-clave-larga"}, "password2": {"una-clave-larga"}})
	res.Body.Close()
	if _, err := e.st.GetUserByUsername("intruso"); err == nil {
		t.Fatal("el asistente no debe poder repetirse")
	}
	if res, _ := e.get(other, "/setup"); res.Header.Get("Location") != "/login" {
		t.Fatal("el asistente ya completado debería llevar al login")
	}
}

func TestSettings(t *testing.T) {
	e := newEnv(t)
	a := e.client()
	e.login(a, "admin", "admin-secreto-1")
	tok := e.csrf(a, "/admin/ajustes")
	res, _ := a.PostForm(e.srv.URL+"/admin/ajustes", url.Values{"csrf": {tok}, "site": {"Estudio Privado"}, "contact": {"Escríbeme a @alguien"}})
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("guardar ajustes: %d", res.StatusCode)
	}
	_, body := e.get(e.client(), "/login")
	if !strings.Contains(body, "Estudio Privado") || !strings.Contains(body, "Escríbeme a @alguien") {
		t.Fatal("el login debería mostrar el nombre y el mensaje de contacto")
	}
	if strings.Contains(body, `class="topbar"`) {
		t.Fatal("el login no debe llevar barra superior")
	}
}

func TestAutoHTTPSCookies(t *testing.T) {
	e := newEnv(t)
	post := func(proto string) *http.Cookie {
		req, _ := http.NewRequest("POST", e.srv.URL+"/login", strings.NewReader("username=admin&password=admin-secreto-1"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if proto != "" {
			req.Header.Set("X-Forwarded-Proto", proto)
		}
		res, err := e.client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		for _, c := range res.Cookies() {
			if c.Name == cookieName {
				return c
			}
		}
		t.Fatal("no hay cookie de sesión")
		return nil
	}
	if post("").Secure {
		t.Fatal("por HTTP directo la cookie no debe ser Secure (si no, el login no funcionaría)")
	}
	// El servidor de pruebas escucha en 127.0.0.1: cuenta como proxy local de confianza.
	if !post("https").Secure {
		t.Fatal("detrás de un proxy HTTPS la cookie debe ser Secure")
	}
}
