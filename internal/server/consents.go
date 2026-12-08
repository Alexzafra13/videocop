package server

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"plataforma/internal/store"
)

// Documentos de consentimiento por vídeo: se guardan en DATA_DIR/consentimientos,
// fuera de lo que se sirve a los suscriptores, y solo los descarga el administrador.

const maxConsentSize = 25 << 20

var consentExts = map[string]string{
	".pdf": "application/pdf", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png",
	".webp": "image/webp", ".heic": "image/heic", ".doc": "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
}

var consentKinds = map[string]string{
	store.ConsentSigned: "Consentimiento firmado",
	store.ConsentID:     "Documento de identidad",
	store.ConsentOther:  "Otro documento",
}

func (s *Server) consentDir() string { return filepath.Join(s.cfg.DataDir, "consentimientos") }

func (s *Server) consentPath(c *store.Consent) string {
	return filepath.Join(s.consentDir(), filepath.Base(c.File))
}

// removeConsentFiles borra del disco los documentos de un vídeo que se elimina.
func (s *Server) removeConsentFiles(files []string) {
	for _, f := range files {
		os.Remove(filepath.Join(s.consentDir(), filepath.Base(f)))
	}
}

func (s *Server) handleAddConsent(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxConsentSize+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			s.renderError(w, r, http.StatusBadRequest, "El documento supera los 25 MB.")
			return
		}
		s.renderError(w, r, http.StatusBadRequest, "No se ha podido leer el documento. Inténtalo de nuevo.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	if !validCSRF(sessionFrom(r), r.PostFormValue("csrf")) {
		s.renderError(w, r, http.StatusForbidden, "La página ha caducado. Vuelve atrás, recárgala e inténtalo de nuevo.")
		return
	}
	person := strings.TrimSpace(r.PostFormValue("person"))
	kind := r.PostFormValue("kind")
	if person == "" || utf8.RuneCountInString(person) > 120 {
		s.renderError(w, r, http.StatusBadRequest, "Escribe el nombre de la persona (máximo 120 caracteres).")
		return
	}
	if !store.ValidConsentKind(kind) {
		kind = store.ConsentOther
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Elige el archivo del documento.")
		return
	}
	defer f.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	if _, ok := consentExts[ext]; !ok {
		s.renderError(w, r, http.StatusBadRequest, "Sube el documento en PDF, foto (JPG, PNG, WEBP, HEIC) o Word.")
		return
	}
	if err := os.MkdirAll(s.consentDir(), 0o750); err != nil {
		s.serverError(w, r, err)
		return
	}
	c, err := s.store.AddConsent(v.ID, person, kind, ext, filepath.Base(hdr.Filename), hdr.Size)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out, err := os.OpenFile(s.consentPath(c), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err == nil {
		_, err = io.Copy(out, f)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		os.Remove(s.consentPath(c))
		s.store.DeleteConsent(c.ID)
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "video", "Subió un consentimiento a «"+v.Title+"»")
	redirect(w, r, "/admin/videos/"+v.ID+"?ok=doc#consentimientos")
}

func (s *Server) consentFromPath(w http.ResponseWriter, r *http.Request) (*store.Consent, bool) {
	id, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	c, err := s.store.GetConsent(id)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	return c, true
}

func (s *Server) handleGetConsent(w http.ResponseWriter, r *http.Request) {
	c, ok := s.consentFromPath(w, r)
	if !ok {
		return
	}
	f, err := os.Open(s.consentPath(c))
	if err != nil {
		s.notFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		s.notFound(w, r)
		return
	}
	ext := strings.ToLower(filepath.Ext(c.File))
	w.Header().Set("Content-Type", consentExts[ext])
	w.Header().Set("Cache-Control", "private, no-store")
	name := strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r < 32 {
			return '_'
		}
		return r
	}, c.OrigName)
	if name == "" {
		name = "documento" + ext
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (s *Server) handleDeleteConsent(w http.ResponseWriter, r *http.Request) {
	c, ok := s.consentFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteConsent(c.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	os.Remove(s.consentPath(c))
	s.audit(r, "video", "Borró un consentimiento")
	redirect(w, r, "/admin/videos/"+c.VideoID+"?ok=doc-borrado#consentimientos")
}
