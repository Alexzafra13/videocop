package server

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

// Ayudas comunes para los formularios con archivos.

// smallUpload lee un formulario con un archivo pequeño (documento o imagen) y
// comprueba el CSRF. Si algo falla, pinta el error y devuelve ok = false; si
// no, el llamador tiene que llamar a cleanup al terminar.
func (s *Server) smallUpload(w http.ResponseWriter, r *http.Request, limit int64, tooBig string) (cleanup func(), ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			s.renderError(w, r, http.StatusBadRequest, tooBig)
		} else {
			s.renderError(w, r, http.StatusBadRequest, "No se ha podido leer el archivo. Inténtalo de nuevo.")
		}
		return nil, false
	}
	cleanup = func() { r.MultipartForm.RemoveAll() }
	if !validCSRF(sessionFrom(r), r.PostFormValue("csrf")) {
		cleanup()
		s.renderError(w, r, http.StatusForbidden, "La página ha caducado. Vuelve atrás, recárgala e inténtalo de nuevo.")
		return nil, false
	}
	return cleanup, true
}

// partText lee un campo de texto de un formulario por partes (hasta max bytes).
func partText(p *multipart.Part, max int64) string {
	v, _ := io.ReadAll(io.LimitReader(p, max))
	return strings.TrimSpace(string(v))
}
