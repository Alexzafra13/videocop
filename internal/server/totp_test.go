package server

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestTOTPCode(t *testing.T) {
	// Vector de prueba del RFC 6238 (SHA-1, secreto «12345678901234567890»).
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	if got := totpCode(secret, 59/30); got != "287082" {
		t.Fatalf("totp = %s", got)
	}
	if _, ok := totpMatch(secret, "287 082", time.Unix(59, 0)); !ok {
		t.Fatal("debería aceptar el código con espacios")
	}
	if _, ok := totpMatch(secret, "287082", time.Unix(59+120, 0)); ok {
		t.Fatal("un código de hace 2 minutos no vale")
	}
}

var codesRe = regexp.MustCompile(`([a-z2-9]{5}-[a-z2-9]{5})`)

func TestTwoStepLogin(t *testing.T) {
	e := newEnv(t)
	a, tok := adminClient(e)
	if _, body := e.get(a, "/admin/cuenta"); !strings.Contains(body, "Verificación en dos pasos") {
		t.Fatal("la cuenta debería ofrecer la verificación en dos pasos")
	}
	res, body := postForm(t, a, e.srv.URL+"/admin/cuenta/2fa", url.Values{"csrf": {tok}})
	if res.StatusCode != 200 || !strings.Contains(body, "data:image/png;base64,") || !strings.Contains(body, "otpauth://totp/") {
		t.Fatalf("debería mostrar el QR: %d", res.StatusCode)
	}
	u, _ := e.st.GetUserByUsername("admin")
	if u.TOTPOn || u.TOTPSecret == "" {
		t.Fatal("el secreto debería estar pendiente")
	}
	// Código erróneo: no se activa.
	if res, _ := postForm(t, a, e.srv.URL+"/admin/cuenta/2fa/activar", url.Values{"csrf": {tok}, "code": {"000000"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("código erróneo: %d", res.StatusCode)
	}
	now := e.st.Now()
	res, body = postForm(t, a, e.srv.URL+"/admin/cuenta/2fa/activar", url.Values{"csrf": {tok}, "code": {totpCode(u.TOTPSecret, now.Unix()/30)}})
	var codes []string
	if i := strings.Index(body, `id="codes">`); i >= 0 {
		codes = codesRe.FindAllString(body[i:i+strings.Index(body[i:], "</pre>")], -1)
	}
	if res.StatusCode != 200 || len(codes) != 8 {
		t.Fatalf("activar: %d, %d códigos", res.StatusCode, len(codes))
	}

	// Entrar ahora pide el código.
	c := e.client()
	res = e.login(c, "admin", "admin-secreto-1")
	if res.Header.Get("Location") != "/login/codigo" {
		t.Fatalf("debería pedir el código: %q", res.Header.Get("Location"))
	}
	if res, _ := e.get(c, "/admin"); res.StatusCode != http.StatusSeeOther {
		t.Fatal("sin el código no debería haber sesión")
	}
	// El mismo código que se usó para activar no vale otra vez.
	if res, _ := postForm(t, c, e.srv.URL+"/login/codigo", url.Values{"code": {totpCode(u.TOTPSecret, now.Unix()/30)}}); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("un código ya usado no debería valer: %d", res.StatusCode)
	}
	// Con un código de recuperación, sí (y solo una vez).
	res, _ = postForm(t, c, e.srv.URL+"/login/codigo", url.Values{"code": {codes[0]}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/admin" {
		t.Fatalf("código de recuperación: %d", res.StatusCode)
	}
	if res, _ := e.get(c, "/admin"); res.StatusCode != 200 {
		t.Fatal("debería haber entrado")
	}
	if e.st.UseRecoveryCode(u.ID, codes[0]) {
		t.Fatal("un código de recuperación no vale dos veces")
	}
	// Con el código del siguiente intervalo también entra.
	d := e.client()
	e.login(d, "admin", "admin-secreto-1")
	res, _ = postForm(t, d, e.srv.URL+"/login/codigo", url.Values{"code": {totpCode(u.TOTPSecret, now.Unix()/30+1)}})
	if res.Header.Get("Location") != "/admin" {
		t.Fatalf("código válido: %d", res.StatusCode)
	}
	// Desactivar con la contraseña.
	tok = e.csrf(d, "/admin")
	if res, _ := postForm(t, d, e.srv.URL+"/admin/cuenta/2fa/desactivar", url.Values{"csrf": {tok}, "current": {"admin-secreto-1"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("desactivar: %d", res.StatusCode)
	}
	if res := e.login(e.client(), "admin", "admin-secreto-1"); res.Header.Get("Location") != "/admin" {
		t.Fatal("sin verificación debería entrar directamente")
	}
}

func postForm(t *testing.T, c *http.Client, u string, v url.Values) (*http.Response, string) {
	t.Helper()
	res, err := c.PostForm(u, v)
	if err != nil {
		t.Fatal(err)
	}
	b := new(strings.Builder)
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	res.Body.Close()
	return res, b.String()
}
