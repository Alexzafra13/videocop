package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestScheduledPublish(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	if err := e.st.SetPublishAt(vid, time.Now().Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	if _, body := e.get(c, "/"); strings.Contains(body, "/v/"+vid) {
		t.Fatal("un vídeo programado no debería verse antes de su fecha")
	}
	if res, _ := e.get(c, "/v/"+vid); res.StatusCode == http.StatusOK {
		t.Fatal("tampoco debería abrirse por enlace")
	}
	a, _ := adminClient(e)
	if _, body := e.get(a, "/admin"); !strings.Contains(body, "Programado") {
		t.Fatal("el administrador debería verlo como programado")
	}
	e.st.SetPublishAt(vid, time.Now().Add(-time.Minute))
	if _, body := e.get(c, "/"); !strings.Contains(body, "/v/"+vid) {
		t.Fatal("ya publicado debería verse")
	}
}

func TestThumbEndpoints(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	a, tok := adminClient(e)
	if _, body := e.get(a, "/admin/videos/"+vid); !strings.Contains(body, `id="miniatura"`) {
		t.Fatal("falta la sección de miniatura")
	}
	if res, _ := a.PostForm(e.srv.URL+"/admin/videos/"+vid+"/thumb", url.Values{"csrf": {tok}, "at": {"abc"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("momento inválido: %d", res.StatusCode)
	}

	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(0, 0, color.Black)
	var pic bytes.Buffer
	png.Encode(&pic, img)
	send := func(csrf string) *http.Response {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		mw.WriteField("csrf", csrf)
		fw, _ := mw.CreateFormFile("image", "a.png")
		fw.Write(pic.Bytes())
		mw.Close()
		req, _ := http.NewRequest("POST", e.srv.URL+"/admin/videos/"+vid+"/thumb/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		res, err := a.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := send("malo"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("sin CSRF: %d", res.StatusCode)
	}
	if res := send(tok); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("subir miniatura: %d", res.StatusCode)
	}
	if _, err := os.Stat(e.s.worker.ThumbPath(vid)); err != nil {
		t.Fatal("no se guardó la miniatura:", err)
	}
}
