package server

import (
	"errors"
	"image"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"plataforma/internal/store"
	"plataforma/internal/transcode"
)

// Galerías de fotos: un contenido más (con su acceso, precio, colaboradores y
// etiquetas) que en vez de vídeo tiene fotos.

const maxPhotoBytes = 40 << 20 // por foto

// readPhotos recibe un formulario con fotos (campo «photo», varias) y las
// guarda en la galería. Si albumID está vacío, crea la galería con el título.
func (s *Server) readPhotos(w http.ResponseWriter, r *http.Request, albumID string) (id string, added int, msg string, err error) {
	sess := sessionFrom(r)
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadSize+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return "", 0, "Formulario no válido.", nil
	}
	csrfOK := validCSRF(sess, r.Header.Get("X-CSRF-Token"))
	var title, description string
	var first image.Image
	bad := 0
	for {
		part, perr := mr.NextPart()
		if perr == io.EOF {
			break
		}
		if perr != nil {
			return albumID, added, uploadErr(perr), nil
		}
		switch part.FormName() {
		case "csrf":
			v, _ := io.ReadAll(io.LimitReader(part, 200))
			csrfOK = csrfOK || validCSRF(sess, string(v))
		case "title":
			v, _ := io.ReadAll(io.LimitReader(part, 1000))
			title = strings.TrimSpace(string(v))
		case "description":
			v, _ := io.ReadAll(io.LimitReader(part, 10000))
			description = strings.TrimSpace(string(v))
		case "photo":
			if !csrfOK {
				return albumID, added, "La página ha caducado. Recarga e inténtalo de nuevo.", nil
			}
			if part.FileName() == "" {
				io.Copy(io.Discard, part)
				continue
			}
			data, rerr := io.ReadAll(io.LimitReader(part, maxPhotoBytes+1))
			if rerr != nil {
				return albumID, added, uploadErr(rerr), nil
			}
			if len(data) > maxPhotoBytes {
				bad++
				continue
			}
			s.photoMu.Lock()
			img, derr := transcode.DecodePhoto(data)
			data = nil
			if derr != nil {
				s.photoMu.Unlock()
				bad++
				continue
			}
			if albumID == "" {
				if title == "" {
					title = "Galería de fotos"
				}
				if utf8.RuneCountInString(title) > 200 {
					title = string([]rune(title)[:200])
				}
				albumID = store.RandomHex(8)
				if _, err := s.store.CreateAlbum(albumID, title, description); err != nil {
					s.photoMu.Unlock()
					return "", 0, "", err
				}
			}
			p, err := s.store.AddPhoto(albumID, 0, 0)
			if err == nil {
				var pw, ph int
				if pw, ph, err = s.worker.SavePhoto(albumID, p.ID, img); err == nil {
					err = s.store.SetPhotoSize(p.ID, pw, ph)
				} else {
					s.store.DeletePhoto(p.ID)
				}
			}
			if err == nil && first == nil {
				first = img
			}
			s.photoMu.Unlock()
			if err != nil {
				return albumID, added, "", err
			}
			added++
		default:
			io.Copy(io.Discard, part)
		}
		part.Close()
	}
	if !csrfOK {
		return albumID, added, "La página ha caducado. Recarga e inténtalo de nuevo.", nil
	}
	if added == 0 {
		if bad > 0 {
			return albumID, 0, "Ninguna foto se pudo leer. Usa fotos JPEG, PNG o WebP de hasta 40 MB.", nil
		}
		return albumID, 0, "Selecciona al menos una foto.", nil
	}
	// Portada: la primera foto de la galería.
	if err := s.refreshCover(albumID); err != nil {
		s.log.Warn("no se pudo hacer la portada", "id", albumID, "err", err)
	}
	if bad > 0 {
		msg = strconv.Itoa(bad) + " archivo(s) no eran fotos válidas y se han omitido."
	}
	return albumID, added, msg, nil
}

// refreshCover rehace la portada de la galería con su primera foto.
func (s *Server) refreshCover(albumID string) error {
	photos, err := s.store.Photos(albumID)
	if err != nil {
		return err
	}
	if len(photos) == 0 {
		os.Remove(s.worker.ThumbPath(albumID))
		return nil
	}
	data, err := os.ReadFile(s.worker.PhotoPath(albumID, photos[0].ID))
	if err != nil {
		return err
	}
	s.photoMu.Lock()
	defer s.photoMu.Unlock()
	img, err := transcode.DecodePhoto(data)
	if err != nil {
		return err
	}
	return s.worker.SaveCover(albumID, img)
}

func (s *Server) handleCreateAlbum(w http.ResponseWriter, r *http.Request) {
	id, _, msg, err := s.readPhotos(w, r, "")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if id == "" {
		s.renderError(w, r, http.StatusBadRequest, msg)
		return
	}
	s.log.Info("galería creada", "id", id)
	s.audit(r, "video", "Creó una galería de fotos")
	redirect(w, r, "/admin/videos/"+id+"?ok=galeria")
}

func (s *Server) handleAddPhotos(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	if !v.IsAlbum() {
		s.notFound(w, r)
		return
	}
	_, added, msg, err := s.readPhotos(w, r, v.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if added == 0 {
		s.renderError(w, r, http.StatusBadRequest, msg)
		return
	}
	s.audit(r, "video", "Añadió fotos a «"+v.Title+"»")
	redirect(w, r, "/admin/videos/"+v.ID+"?ok=fotos#fotos")
}

func (s *Server) photoFromPath(w http.ResponseWriter, r *http.Request) (*store.Photo, bool) {
	id, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	p, err := s.store.GetPhoto(id)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	return p, true
}

func (s *Server) handleDeletePhoto(w http.ResponseWriter, r *http.Request) {
	p, ok := s.photoFromPath(w, r)
	if !ok {
		return
	}
	photos, err := s.store.Photos(p.AlbumID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.store.DeletePhoto(p.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	os.Remove(s.worker.PhotoPath(p.AlbumID, p.ID))
	os.Remove(s.worker.PhotoThumbPath(p.AlbumID, p.ID))
	if len(photos) > 0 && photos[0].ID == p.ID {
		if err := s.refreshCover(p.AlbumID); err != nil {
			s.log.Warn("no se pudo hacer la portada", "id", p.AlbumID, "err", err)
		}
	}
	s.audit(r, "video", "Borró una foto")
	redirect(w, r, "/admin/videos/"+p.AlbumID+"?ok=foto-borrada#fotos")
}

func (s *Server) handlePhotoCover(w http.ResponseWriter, r *http.Request) {
	p, ok := s.photoFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.MovePhotoFirst(p.AlbumID, p.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.refreshCover(p.AlbumID); err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/admin/videos/"+p.AlbumID+"?ok=portada#fotos")
}

// handlePhoto sirve una foto (o su miniatura) a quien tiene acceso a la galería.
func (s *Server) handlePhoto(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if !videoIDRe.MatchString(id) || err != nil {
		http.NotFound(w, r)
		return
	}
	v, err := s.store.GetVideo(id)
	if err != nil || !v.IsAlbum() || !s.mayList(sessionFrom(r).User, id) {
		http.NotFound(w, r)
		return
	}
	if !s.canWatchID(sessionFrom(r).User, v) {
		http.Error(w, "No autorizado", http.StatusForbidden)
		return
	}
	path := s.worker.PhotoPath(id, pid)
	if r.PathValue("size") == "mini" {
		path = s.worker.PhotoThumbPath(id, pid)
	} else if r.PathValue("size") != "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Disposition", "inline")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// albumNotices completa los avisos de la página de edición para las galerías.
var albumNotices = map[string]string{
	"galeria":      "Galería creada. Revisa el acceso y el precio y guarda.",
	"fotos":        "Fotos añadidas.",
	"foto-borrada": "Foto eliminada.",
	"portada":      "Portada cambiada.",
	"miniatura":    "Miniatura cambiada.",
}

// ---------- miniatura elegida ----------

// handleThumbAt pone de miniatura el fotograma del momento que elige el administrador.
func (s *Server) handleThumbAt(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	at, ok := parseClock(strings.TrimSpace(r.PostFormValue("at")))
	if !ok || v.IsAlbum() {
		s.renderError(w, r, http.StatusBadRequest, "Escribe el momento como minutos:segundos, por ejemplo 1:30.")
		return
	}
	if err := s.worker.ThumbAt(v.ID, at); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "video", "Cambió la miniatura de «"+v.Title+"»")
	redirect(w, r, "/admin/videos/"+v.ID+"?ok=miniatura")
}

// handleThumbUpload pone de miniatura una imagen subida (ajustada a 16:9).
func (s *Server) handleThumbUpload(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "La imagen supera los 40 MB.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	if !validCSRF(sessionFrom(r), r.FormValue("csrf")) {
		s.renderError(w, r, http.StatusForbidden, "La página ha caducado. Recarga e inténtalo de nuevo.")
		return
	}
	f, _, err := r.FormFile("image")
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Elige una imagen.")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPhotoBytes))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, uploadErr(err))
		return
	}
	s.photoMu.Lock()
	img, err := transcode.DecodePhoto(data)
	if err == nil {
		err = s.worker.SaveCover(v.ID, img)
	}
	s.photoMu.Unlock()
	if errors.Is(err, transcode.ErrNotImage) {
		s.renderError(w, r, http.StatusBadRequest, "Usa una imagen JPEG, PNG o WebP.")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "video", "Subió una miniatura para «"+v.Title+"»")
	redirect(w, r, "/admin/videos/"+v.ID+"?ok=miniatura")
}
