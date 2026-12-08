package server

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseTags(t *testing.T) {
	got := parseTags(" Pareja, #Exterior ,pareja,,  lencería   roja ")
	if want := []string{"pareja", "exterior", "lencería roja"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestSearchAndTags(t *testing.T) {
	e := newEnv(t)
	const other = "fedcba9876543210"
	e.readyVideo(vid)
	e.readyVideo(other)
	a, tok := adminClient(e)
	a.PostForm(e.srv.URL+"/admin/videos/"+vid, url.Values{"csrf": {tok}, "title": {"Tarde en la piscina"}, "access": {"sub"}, "preview_len": {"8"}, "tags": {"Exterior, verano"}})
	a.PostForm(e.srv.URL+"/admin/videos/"+other, url.Values{"csrf": {tok}, "title": {"Noche de lencería"}, "access": {"sub"}, "preview_len": {"8"}, "tags": {"interior"}})
	if v, _ := e.st.GetVideo(vid); !reflect.DeepEqual(v.Tags, []string{"exterior", "verano"}) {
		t.Fatalf("etiquetas: %q", v.Tags)
	}
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	_, body := e.get(c, "/")
	if !strings.Contains(body, "#exterior") || !strings.Contains(body, `name="q"`) {
		t.Fatal("faltan el buscador o las etiquetas")
	}
	_, body = e.get(c, "/?q=LENCERIA")
	if !strings.Contains(body, "Noche de lencería") || strings.Contains(body, "Tarde en la piscina") {
		t.Fatal("la búsqueda debería ignorar tildes y mayúsculas")
	}
	_, body = e.get(c, "/?tag=verano")
	if !strings.Contains(body, "Tarde en la piscina") || strings.Contains(body, "Noche de lencería") {
		t.Fatal("filtro por etiqueta")
	}
	if _, body = e.get(c, "/?q=nada-de-nada"); !strings.Contains(body, "No hay vídeos") {
		t.Fatal("sin resultados")
	}
	if _, body = e.get(c, "/v/"+vid); !strings.Contains(body, `href="/?tag=verano"`) {
		t.Fatal("el vídeo debería enlazar sus etiquetas")
	}
}
