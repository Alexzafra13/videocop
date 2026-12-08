package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func multipartBody(fields map[string]string, fileField, fileName string, content []byte) (*bytes.Buffer, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	if fileField != "" {
		fw, _ := mw.CreateFormFile(fileField, fileName)
		fw.Write(content)
	}
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestConsents(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	a, tok := adminClient(e)
	if _, body := e.get(a, "/admin"); !strings.Contains(body, "Sin consentimiento") {
		t.Fatal("debería avisar de que el vídeo no tiene consentimientos")
	}
	// Tipo de archivo no permitido.
	body, ct := multipartBody(map[string]string{"csrf": tok, "person": "Marta", "kind": "identidad"}, "file", "x.exe", []byte("MZ"))
	if res, _ := a.Post(e.srv.URL+"/admin/videos/"+vid+"/consents", ct, body); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("un .exe debería rechazarse: %d", res.StatusCode)
	}
	// Sin CSRF.
	body, ct = multipartBody(map[string]string{"csrf": "no", "person": "Marta"}, "file", "dni.pdf", []byte("%PDF"))
	if res, _ := a.Post(e.srv.URL+"/admin/videos/"+vid+"/consents", ct, body); res.StatusCode != http.StatusForbidden {
		t.Fatalf("sin CSRF debería dar 403: %d", res.StatusCode)
	}
	body, ct = multipartBody(map[string]string{"csrf": tok, "person": "Marta López", "kind": "identidad"}, "file", "dni marta.pdf", []byte("%PDF-1.4 prueba"))
	res, _ := a.Post(e.srv.URL+"/admin/videos/"+vid+"/consents", ct, body)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("subir documento: %d", res.StatusCode)
	}
	_, page := e.get(a, "/admin/videos/"+vid)
	m := regexp.MustCompile(`href="/admin/consents/(\d+)"`).FindStringSubmatch(page)
	if m == nil || !strings.Contains(page, "Marta López") {
		t.Fatal("el documento debería aparecer en el vídeo")
	}
	res, got := e.get(a, "/admin/consents/"+m[1])
	if res.StatusCode != 200 || got != "%PDF-1.4 prueba" || !strings.Contains(res.Header.Get("Content-Disposition"), "dni marta.pdf") {
		t.Fatalf("descargar documento: %d %q", res.StatusCode, res.Header.Get("Content-Disposition"))
	}
	if _, body := e.get(a, "/admin"); strings.Contains(body, "Sin consentimiento") {
		t.Fatal("con documento ya no debería avisar")
	}
	// Un suscriptor no puede descargarlo.
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	if res, _ := e.get(c, "/admin/consents/"+m[1]); res.StatusCode != http.StatusNotFound {
		t.Fatalf("un suscriptor no debería poder descargarlo: %d", res.StatusCode)
	}
	// Al borrar el vídeo se borra el archivo.
	if left, _ := os.ReadDir(filepath.Join(e.dir, "consentimientos")); len(left) != 1 {
		t.Fatalf("debería haber un documento en disco: %d", len(left))
	}
	a.PostForm(e.srv.URL+"/admin/videos/"+vid+"/delete", url.Values{"csrf": {tok}})
	if left, _ := os.ReadDir(filepath.Join(e.dir, "consentimientos")); len(left) != 0 {
		t.Fatalf("al borrar el vídeo deberían borrarse sus documentos: %d", len(left))
	}
}
