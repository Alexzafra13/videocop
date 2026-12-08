package server

// Vídeos en el panel: subida, edición, reintentos y estado del procesado.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"plataforma/internal/store"
)

// handleUpload recibe el vídeo en streaming (sin cargarlo en memoria) y lo pone en cola.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	isFetch := r.Header.Get("X-Requested-With") == "fetch"
	fail := func(status int, msg string) {
		if isFetch {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]string{"error": msg})
			return
		}
		s.renderError(w, r, status, msg)
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadSize+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		fail(http.StatusBadRequest, "Formulario no válido.")
		return
	}
	csrfOK := validCSRF(sess, r.Header.Get("X-CSRF-Token"))
	id := store.RandomHex(8)
	partPath := s.worker.UploadPath(id) + ".part"
	defer os.Remove(partPath) // por si algo falla a medias

	var title, description, sourceName string
	gotFile := false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(http.StatusBadRequest, uploadErr(err))
			return
		}
		switch part.FormName() {
		case "csrf":
			csrfOK = csrfOK || validCSRF(sess, partText(part, 200))
		case "title":
			title = partText(part, 1000)
		case "description":
			description = partText(part, 10000)
		case "file":
			if !csrfOK {
				fail(http.StatusForbidden, "La página ha caducado. Recarga e inténtalo de nuevo.")
				return
			}
			if part.FileName() == "" || gotFile {
				io.Copy(io.Discard, part)
				continue
			}
			sourceName = filepath.Base(part.FileName())
			f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			_, err = io.CopyBuffer(f, part, make([]byte, 1<<20))
			cerr := f.Close()
			if err != nil {
				fail(http.StatusBadRequest, uploadErr(err))
				return
			}
			if cerr != nil {
				s.serverError(w, r, cerr)
				return
			}
			gotFile = true
		default:
			io.Copy(io.Discard, part)
		}
		part.Close()
	}
	if !csrfOK {
		fail(http.StatusForbidden, "La página ha caducado. Recarga e inténtalo de nuevo.")
		return
	}
	if !gotFile {
		fail(http.StatusBadRequest, "Selecciona un archivo de vídeo.")
		return
	}
	if title == "" {
		title = strings.TrimSuffix(sourceName, filepath.Ext(sourceName))
	}
	if utf8.RuneCountInString(title) > 200 {
		title = string([]rune(title)[:200])
	}
	if err := os.Rename(partPath, s.worker.UploadPath(id)); err != nil {
		s.serverError(w, r, err)
		return
	}
	if _, err := s.store.CreateVideo(id, title, description, sourceName); err != nil {
		os.Remove(s.worker.UploadPath(id))
		s.serverError(w, r, err)
		return
	}
	s.worker.Enqueue(id)
	s.log.Info("vídeo subido", "id", id, "archivo", sourceName)
	if isFetch {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id": id, "redirect": "/admin?ok=subido#videos"})
		return
	}
	s.audit(r, "video", "Subió el vídeo «"+title+"»")
	redirect(w, r, "/admin?ok=subido#videos")
}

func uploadErr(err error) string {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return "El archivo supera el tamaño máximo permitido."
	}
	return "La subida se ha interrumpido. Inténtalo de nuevo."
}

func (s *Server) videoFromPath(w http.ResponseWriter, r *http.Request) (*store.Video, bool) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		s.notFound(w, r)
		return nil, false
	}
	v, err := s.store.GetVideo(id)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	return v, true
}

func (s *Server) handleEditVideoPage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	collabs, err := s.store.ListCollaborators()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	current, err := s.store.VideoCollaborators()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	shares := map[int64]int{}
	for _, c := range current[v.ID] {
		shares[c.UserID] = c.Share
	}
	type opt struct {
		*store.User
		On    bool
		Share int
	}
	opts := make([]opt, 0, len(collabs))
	for _, c := range collabs {
		pct, on := shares[c.ID]
		opts = append(opts, opt{User: c, On: on, Share: pct})
	}
	docs, err := s.store.ListConsents(v.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	all, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var photos []store.Photo
	if v.IsAlbum() {
		if photos, err = s.store.Photos(v.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	notice := editNotices[r.URL.Query().Get("ok")]
	if notice == "" {
		notice = albumNotices[r.URL.Query().Get("ok")]
	}
	s.render(w, r, "video_edit.html", http.StatusOK, map[string]any{
		"Video": v, "Collabs": opts, "AllTags": popularTags(all, 0), "TagList": strings.Join(v.Tags, ", "),
		"Scheduled":    v.PublishAt.After(s.store.Now()),
		"PublishValue": v.PublishAt.In(s.cfg.Location).Format("2006-01-02T15:04"), "Consents": docs, "ConsentKinds": consentKinds,
		"Notice": notice, "Photos": photos,
	})
}

func (s *Server) handleEditVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	title := strings.TrimSpace(r.PostFormValue("title"))
	description := strings.TrimSpace(r.PostFormValue("description"))
	if title == "" || utf8.RuneCountInString(title) > 200 || utf8.RuneCountInString(description) > 5000 {
		s.renderError(w, r, http.StatusBadRequest, "El título es obligatorio (máx. 200 caracteres) y la descripción admite hasta 5000.")
		return
	}
	access := r.PostFormValue("access")
	if !store.ValidAccess(access) {
		access = store.AccessSub
	}
	price := v.PriceCents
	if access != store.AccessSub {
		var ok bool
		if price, ok = parsePrice(r.PostFormValue("price")); !ok {
			s.renderError(w, r, http.StatusBadRequest, "Para venderlo suelto, escribe un precio válido, por ejemplo 9,99.")
			return
		}
	}
	plen, _ := strconv.ParseFloat(r.PostFormValue("preview_len"), 64)
	if plen < 0 || plen > 60 {
		plen = 8
	}
	pstart := -1.0
	if in := strings.TrimSpace(r.PostFormValue("preview_start")); in != "" {
		sec, ok := parseClock(in)
		if !ok {
			s.renderError(w, r, http.StatusBadRequest, "El inicio de la vista previa no es válido. Escríbelo como minutos:segundos, por ejemplo 1:30, o déjalo vacío para elegirlo solo.")
			return
		}
		pstart = sec
	}
	// Publicación programada (vacío = publicarlo ya).
	var publishAt time.Time
	if in := strings.TrimSpace(r.PostFormValue("publish_at")); in != "" {
		t, err := time.ParseInLocation("2006-01-02T15:04", in, s.cfg.Location)
		if err != nil {
			s.renderError(w, r, http.StatusBadRequest, "La fecha de publicación no es válida.")
			return
		}
		if t.After(s.store.Now()) {
			publishAt = t
		}
	}
	// Colaboradores marcados, cada uno con su porcentaje de las ventas.
	var collabShares map[int64]int
	if r.PostFormValue("collabs") == "1" {
		collabShares = map[int64]int{}
		for _, raw := range r.PostForm["collab"] {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				continue
			}
			pct, ok := parseShare(r.PostFormValue("share_" + raw))
			if !ok {
				s.renderError(w, r, http.StatusBadRequest, "El porcentaje de cada colaborador debe ser un número entre 0 y 100.")
				return
			}
			collabShares[id] = pct
		}
	}
	if err := s.store.UpdateVideoMeta(v.ID, title, description); err != nil {
		s.serverError(w, r, err)
		return
	}
	if !publishAt.Equal(v.PublishAt) && !(publishAt.IsZero() && !v.PublishAt.After(s.store.Now())) {
		if err := s.store.SetPublishAt(v.ID, publishAt); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	if err := s.store.SetVideoTags(v.ID, parseTags(r.PostFormValue("tags"))); err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.store.UpdateVideoSale(v.ID, access, price); err != nil {
		s.serverError(w, r, err)
		return
	}
	if collabShares != nil {
		if err := s.store.SetVideoCollaborators(v.ID, collabShares); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	s.audit(r, "video", "Editó «"+title+"»")
	if v.IsAlbum() {
		redirect(w, r, "/admin?ok=guardado#videos")
		return
	}
	if pstart != v.PreviewStart || plen != v.PreviewLen || (!v.PreviewReady && plen > 0) {
		if err := s.store.SetPreview(v.ID, pstart, plen); err != nil {
			s.serverError(w, r, err)
			return
		}
		if v.Ready() {
			s.worker.RequestPreview(v.ID)
		}
	}

	redirect(w, r, "/admin?ok=guardado#videos")
}

func (s *Server) handleRetryVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	if v.Status != store.StatusFailed {
		redirect(w, r, "/admin#videos")
		return
	}
	if _, err := os.Stat(s.worker.UploadPath(v.ID)); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "El archivo original ya no está. Elimina el vídeo y súbelo de nuevo.")
		return
	}
	if err := s.store.SetVideoProcessing(v.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.worker.Enqueue(v.ID)
	redirect(w, r, "/admin?ok=reintentando#videos")
}

func (s *Server) handleDeleteVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	docs := s.store.ConsentFiles(v.ID)
	if err := s.store.DeleteVideo(v.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.worker.Remove(v.ID, v.SourceName)
	s.removeConsentFiles(docs)
	forgetUsage()
	s.audit(r, "video", "Borró «"+v.Title+"»")
	redirect(w, r, "/admin?ok=video-borrado#videos")
}

// handleVideoStatus devuelve el estado de los vídeos para actualizar el progreso en el panel.
func (s *Server) handleVideoStatus(w http.ResponseWriter, r *http.Request) {
	videos, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	type item struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Progress int    `json:"progress"`
	}
	out := make([]item, 0, len(videos))
	for _, v := range videos {
		out = append(out, item{v.ID, v.Status, v.Progress})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}

// parseClock lee «1:30», «01:02:03» o «90» como segundos.
func parseClock(in string) (float64, bool) {
	parts := strings.Split(in, ":")
	if len(parts) > 3 {
		return 0, false
	}
	total := 0.0
	for i, p := range parts {
		n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(p), ",", "."), 64)
		if err != nil || n < 0 || (i > 0 && n >= 60) {
			return 0, false
		}
		total = total*60 + n
	}
	return total, true
}
