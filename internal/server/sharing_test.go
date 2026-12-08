package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func loginUA(e *testEnv, c *http.Client, user, pass, ua string) *http.Response {
	req, _ := http.NewRequest("POST", e.srv.URL+"/login", strings.NewReader(url.Values{"username": {user}, "password": {pass}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", ua)
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
	return res
}

var testUAs = []string{
	"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1",
	"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36 Edg/120.0",
}

func TestLoginHelpers(t *testing.T) {
	if got := loginNet("83.45.12.9"); got != "83.45.0.0/16" {
		t.Errorf("loginNet v4 = %q", got)
	}
	if got := loginNet("2a01:4f8:1:2:3::1"); got != "2a01:4f8:1::/48" {
		t.Errorf("loginNet v6 = %q", got)
	}
	for ua, want := range map[string]string{testUAs[0]: "iPhone · Safari", testUAs[1]: "Android · Chrome", testUAs[2]: "Windows · Edge"} {
		if got := loginDevice(ua); got != want {
			t.Errorf("loginDevice = %q, quiero %q", got, want)
		}
	}
}

func TestSharedAccount(t *testing.T) {
	e := newEnv(t)
	u, _ := e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	for _, ua := range testUAs[:2] {
		loginUA(e, c, "lucas", "clave-lucas-1", ua)
	}
	if got, _ := e.st.GetUser(u.ID); got.Alert != "" {
		t.Fatal("dos aparatos todavía es normal")
	}
	loginUA(e, c, "lucas", "clave-lucas-1", testUAs[2])
	got, _ := e.st.GetUser(u.ID)
	if !strings.Contains(got.Alert, "cuenta compartida") || got.Disabled {
		t.Fatalf("debería avisar sin desactivar: %+v", got)
	}

	// Con el bloqueo activado, el siguiente acceso la desactiva.
	e.st.SetSetting(settingShareBlk, "1")
	if res := loginUA(e, c, "lucas", "clave-lucas-1", testUAs[0]); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("debería rechazar el acceso: %d", res.StatusCode)
	}
	if got, _ = e.st.GetUser(u.ID); !got.Disabled {
		t.Fatal("debería estar desactivada")
	}

	// Al reactivarla se empieza de cero.
	a, tok := adminClient(e)
	a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/enable", url.Values{"csrf": {tok}})
	got, _ = e.st.GetUser(u.ID)
	if got.Disabled || got.Alert != "" {
		t.Fatalf("reactivada debería quedar limpia: %+v", got)
	}
	if res := loginUA(e, c, "lucas", "clave-lucas-1", testUAs[1]); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("debería poder entrar: %d", res.StatusCode)
	}
}
