package server

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	videoIDRe   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	mediaFileRe = regexp.MustCompile(`^(master\.m3u8|v[0-9]/index\.m3u8|v[0-9]/seg_[0-9]{5}\.ts)$`)
)

func (s *Server) handleGallery(w http.ResponseWriter, r *http.Request) {
	oldest := r.URL.Query().Get("orden") == "antiguos"
	videos, err := s.store.ListVideos(true, oldest)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "gallery.html", http.StatusOK, map[string]any{
		"Videos": videos,
		"Oldest": oldest,
	})
}

func (s *Server) handlePlayer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		s.notFound(w, r)
		return
	}
	v, err := s.store.GetVideo(id)
	if err != nil || !v.Ready() {
		s.notFound(w, r)
		return
	}
	s.render(w, r, "player.html", http.StatusOK, map[string]any{"Video": v})
}

// handleMedia sirve listas HLS y segmentos (cifrados) tras comprobar el acceso.
func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	if !videoIDRe.MatchString(id) || !mediaFileRe.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	v, err := s.store.GetVideo(id)
	if err != nil || !v.Ready() {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.worker.HLSDir(id), filepath.FromSlash(file)))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(file, ".m3u8") {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "private, no-cache")
	} else {
		w.Header().Set("Content-Type", "video/mp2t")
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// handleKey entrega la clave AES del vídeo: sin ella los segmentos no se pueden reproducir.
func (s *Server) handleKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	v, err := s.store.GetVideo(id)
	if err != nil || !v.Ready() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(v.Key)
}

func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	if _, err := s.store.GetVideo(id); err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(s.worker.ThumbPath(id))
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
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
