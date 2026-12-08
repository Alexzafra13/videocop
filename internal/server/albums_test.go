package server

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func testImage(w, h int, enc string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var b bytes.Buffer
	if enc == "png" {
		png.Encode(&b, img)
	} else {
		jpeg.Encode(&b, img, nil)
	}
	return b.Bytes()
}

func photosBody(fields map[string]string, files map[string][]byte) (*bytes.Buffer, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for name, data := range files {
		fw, _ := mw.CreateFormFile("photo", name)
		fw.Write(data)
	}
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestAlbums(t *testing.T) {
	e := newEnv(t)
	a, tok := adminClient(e)

	// Sin CSRF no se crea.
	body, ct := photosBody(map[string]string{"csrf": "no", "title": "X"}, map[string][]byte{"a.jpg": testImage(50, 40, "jpg")})
	if res, _ := a.Post(e.srv.URL+"/admin/albums", ct, body); res.StatusCode == http.StatusSeeOther {
		t.Fatal("sin CSRF no debería crear la galería")
	}
	// Un archivo que no es imagen se rechaza.
	body, ct = photosBody(map[string]string{"csrf": tok, "title": "X"}, map[string][]byte{"a.jpg": []byte("hola")})
	if res, _ := a.Post(e.srv.URL+"/admin/albums", ct, body); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("no imagen: %d", res.StatusCode)
	}

	body, ct = photosBody(map[string]string{"csrf": tok, "title": "Playa"},
		map[string][]byte{"a.jpg": testImage(3000, 2000, "jpg"), "b.png": testImage(300, 400, "png")})
	res, err := a.Post(e.srv.URL+"/admin/albums", ct, body)
	if err != nil || res.StatusCode != http.StatusSeeOther {
		t.Fatalf("crear galería: %v %d", err, res.StatusCode)
	}
	id := regexp.MustCompile(`/admin/videos/([0-9a-f]{16})`).FindStringSubmatch(res.Header.Get("Location"))[1]
	v, _ := e.st.GetVideo(id)
	if !v.IsAlbum() || !v.Ready() || v.Photos != 2 || v.Title != "Playa" {
		t.Fatalf("galería: %+v", v)
	}
	photos, _ := e.st.Photos(id)
	if photos[0].Width > 2048 && photos[0].Height > 2048 {
		t.Fatalf("no se ha reducido: %+v", photos[0])
	}

	// Solo a la venta: un suscriptor la ve bloqueada y no puede pedir las fotos.
	a.PostForm(e.srv.URL+"/admin/videos/"+id, url.Values{"csrf": {tok}, "title": {"Playa"}, "access": {"buy"}, "price": {"5"}, "tags": {"playa"}})
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	if _, b := e.get(c, "/"); !strings.Contains(b, "Playa") {
		t.Fatal("la galería debería salir en la web")
	}
	_, b := e.get(c, "/v/"+id)
	if !strings.Contains(b, "Galería de compra individual") || strings.Contains(b, "/foto/") {
		t.Fatal("debería verse bloqueada y sin fotos")
	}
	photoURL := "/foto/" + id + "/" + itoa(photos[0].ID)
	if res, _ := e.get(c, photoURL, "Sec-Fetch-Site", "same-origin", "Sec-Fetch-Dest", "image"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("foto sin acceso: %d", res.StatusCode)
	}

	// Comprada, la ve entera.
	u, _ := e.st.GetUserByUsername("lucas")
	e.st.AddPurchase(u.ID, id)
	_, b = e.get(c, "/v/"+id)
	if !strings.Contains(b, `class="photo-grid"`) || !strings.Contains(b, photoURL+"/mini") {
		t.Fatal("tras comprarla debería ver las fotos")
	}
	res, img := e.get(c, photoURL, "Sec-Fetch-Site", "same-origin", "Sec-Fetch-Dest", "image")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || len(img) < 100 {
		t.Fatalf("foto: %d", res.StatusCode)
	}
	if res, _ := e.get(c, photoURL+"/otra", "Sec-Fetch-Site", "same-origin"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("tamaño desconocido: %d", res.StatusCode)
	}

	// Añadir, poner de portada y borrar.
	body, ct = photosBody(map[string]string{"csrf": tok}, map[string][]byte{"c.jpg": testImage(80, 80, "jpg")})
	if res, _ := a.Post(e.srv.URL+"/admin/videos/"+id+"/photos", ct, body); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("añadir fotos: %d", res.StatusCode)
	}
	photos, _ = e.st.Photos(id)
	last := photos[len(photos)-1]
	a.PostForm(e.srv.URL+"/admin/photos/"+itoa(last.ID)+"/cover", url.Values{"csrf": {tok}})
	if photos, _ = e.st.Photos(id); photos[0].ID != last.ID {
		t.Fatal("la foto debería pasar a ser la portada")
	}
	for _, p := range photos {
		a.PostForm(e.srv.URL+"/admin/photos/"+itoa(p.ID)+"/delete", url.Values{"csrf": {tok}})
	}
	// Sin fotos deja de publicarse.
	if _, b := e.get(c, "/"); strings.Contains(b, "Playa") {
		t.Fatal("una galería vacía no debería salir")
	}
	if vs, _ := e.st.ListVideos(true, false); len(vs) != 0 {
		t.Fatalf("publicados: %d", len(vs))
	}
}
