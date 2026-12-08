package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestContinueAndFavorites(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid) // dura 61 s en las pruebas
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	tok := e.csrf(c, "/v/"+vid)

	if _, body := e.get(c, "/"); strings.Contains(body, "Seguir viendo") {
		t.Fatal("sin empezar no debería salir «Seguir viendo»")
	}
	res, _ := c.PostForm(e.srv.URL+"/v/"+vid+"/progreso", url.Values{"csrf": {tok}, "pos": {"30"}})
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("guardar progreso: %d", res.StatusCode)
	}
	_, body := e.get(c, "/")
	if !strings.Contains(body, "Seguir viendo") || !strings.Contains(body, `class="vprog"`) {
		t.Fatal("debería salir en «Seguir viendo» con su barra")
	}
	if _, body := e.get(c, "/v/"+vid); !strings.Contains(body, `data-resume="30"`) {
		t.Fatal("el reproductor debería seguir por donde iba")
	}
	// Sin CSRF no se guarda; casi al final cuenta como terminado.
	if res, _ := c.PostForm(e.srv.URL+"/v/"+vid+"/progreso", url.Values{"pos": {"30"}}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("sin CSRF: %d", res.StatusCode)
	}
	c.PostForm(e.srv.URL+"/v/"+vid+"/progreso", url.Values{"csrf": {tok}, "pos": {"59"}})
	if _, body := e.get(c, "/"); strings.Contains(body, "Seguir viendo") {
		t.Fatal("terminado no debería seguir en «Seguir viendo»")
	}

	// Favoritos.
	req, _ := http.NewRequest("POST", e.srv.URL+"/v/"+vid+"/favorito", strings.NewReader(url.Values{"csrf": {tok}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Requested-With", "fetch")
	res, _ = c.Do(req)
	if res.StatusCode != 200 {
		t.Fatalf("favorito: %d", res.StatusCode)
	}
	_, body = e.get(c, "/?ver=favoritos")
	if !strings.Contains(body, "Tus favoritos") || !strings.Contains(body, "/v/"+vid) {
		t.Fatal("debería salir en favoritos")
	}
	c.PostForm(e.srv.URL+"/v/"+vid+"/favorito", url.Values{"csrf": {tok}})
	if _, body = e.get(c, "/?ver=favoritos"); !strings.Contains(body, "Aún no tienes favoritos") {
		t.Fatal("quitado de favoritos")
	}
	if _, body = e.get(c, "/?ver=compras"); !strings.Contains(body, "Aún no has comprado") {
		t.Fatal("sin compras")
	}
}
