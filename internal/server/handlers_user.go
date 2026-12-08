package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"plataforma/internal/store"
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
	u := sessionFrom(r).User
	if videos, err = s.visibleTo(u, videos); err != nil {
		s.serverError(w, r, err)
		return
	}
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if utf8.RuneCountInString(query) > 100 {
		query = string([]rune(query)[:100])
	}
	tag := strings.ToLower(strings.TrimSpace(q.Get("tag")))
	view := q.Get("ver")
	if view != "favoritos" && view != "compras" {
		view = ""
	}
	tags := popularTags(videos, 24)
	total := len(videos)
	all, err := s.cards(u, videos)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	hasFavs, hasBought := false, false
	for _, c := range all {
		hasFavs = hasFavs || c.Fav
		hasBought = hasBought || c.Owned
	}
	videos = filterVideos(videos, query, tag)
	keep := map[string]bool{}
	for _, v := range videos {
		keep[v.ID] = true
	}
	var cs []card
	for _, c := range all {
		if keep[c.ID] && (view == "" || view == "favoritos" && c.Fav || view == "compras" && c.Owned) {
			cs = append(cs, c)
		}
	}
	filtering := query != "" || tag != "" || view != ""
	data := map[string]any{"Oldest": oldest, "Videos": cs, "Query": query, "Tag": tag, "Tags": tags,
		"Filtering": filtering, "Total": total, "View": view, "HasFavs": hasFavs, "HasBought": hasBought}
	if !filtering {
		data["Continue"] = s.continueWatching(u, all)
	}
	// En orden de novedad, el último vídeo se destaca arriba.
	if !oldest && !filtering && len(cs) > 0 {
		data["Featured"] = cs[0]
		data["Rest"] = cs[1:]
	} else {
		data["Rest"] = cs
	}
	s.render(w, r, "gallery.html", http.StatusOK, data)
}

// continueWatching devuelve los vídeos empezados, el último visto primero.
func (s *Server) continueWatching(u *store.User, cs []card) []card {
	_, at, err := s.store.Progress(u.ID)
	if err != nil || len(at) == 0 {
		return nil
	}
	var out []card
	for _, c := range cs {
		if c.Progress > 0 && !c.Locked {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return at[out[i].ID].After(at[out[j].ID]) })
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

// handleProgress guarda por dónde va el vídeo (lo envía el reproductor).
func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u := sessionFrom(r).User
	if !videoIDRe.MatchString(id) || !s.mayList(u, id) {
		http.NotFound(w, r)
		return
	}
	v, err := s.store.GetVideo(id)
	if err != nil || v.IsAlbum() {
		http.NotFound(w, r)
		return
	}
	pos, err := strconv.ParseFloat(r.PostFormValue("pos"), 64)
	if err != nil || pos < 0 || pos > v.Duration+5 {
		http.Error(w, "Posición no válida", http.StatusBadRequest)
		return
	}
	// Al principio o casi al final cuenta como no empezado / terminado.
	if pos < 10 || (v.Duration > 0 && pos > v.Duration-15) {
		pos = 0
	}
	if err := s.store.SetProgress(u.ID, id, pos); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleFavorite marca o desmarca un favorito.
func (s *Server) handleFavorite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u := sessionFrom(r).User
	if !videoIDRe.MatchString(id) || !s.mayList(u, id) {
		s.notFound(w, r)
		return
	}
	if _, err := s.store.GetVideo(id); err != nil {
		s.notFound(w, r)
		return
	}
	on, err := s.store.ToggleFavorite(u.ID, id)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if r.Header.Get("X-Requested-With") == "fetch" {
		w.Header().Set("Content-Type", "application/json")
		if on {
			io.WriteString(w, `{"fav":true}`)
		} else {
			io.WriteString(w, `{"fav":false}`)
		}
		return
	}
	redirect(w, r, "/v/"+id)
}

func (s *Server) handlePlayer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		s.notFound(w, r)
		return
	}
	v, err := s.store.GetVideo(id)
	if err != nil || !v.Ready() || !s.mayList(sessionFrom(r).User, v.ID) {
		s.notFound(w, r)
		return
	}
	// «Más vídeos»: el resto, empezando por los que se publicaron justo antes de este.
	all, err := s.store.ListVideos(true, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var before, after []*store.Video
	seen := false
	for _, o := range all {
		switch {
		case o.ID == v.ID:
			seen = true
		case seen:
			before = append(before, o)
		default:
			after = append(after, o)
		}
	}
	more := append(before, after...)
	if more, err = s.visibleTo(sessionFrom(r).User, more); err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(more) > 12 {
		more = more[:12]
	}
	sess := sessionFrom(r)
	moreCards, err := s.cards(sess.User, more)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := map[string]any{"Video": v, "More": moreCards, "IOSNativeFS": s.iosNativeFS(),
		"Fav": s.store.IsFavorite(sess.User.ID, v.ID)}
	if pos, _, err := s.store.Progress(sess.User.ID); err == nil && pos[v.ID] > 0 {
		data["Resume"] = int(pos[v.ID])
	}
	owned := !sess.User.IsAdmin && s.store.HasPurchase(sess.User.ID, v.ID)
	collab := sess.User.IsCollab() && s.store.IsCollaborator(sess.User.ID, v.ID)
	if s.canWatch(sess.User, v, owned, collab) {
		if !v.IsAlbum() {
			data["Ticket"], data["TicketMask"] = s.tickets.issue(sess.TokenHash, v.ID, s.store.Now())
		}
		data["Owned"] = owned
		data["Collab"] = collab
		s.countView(sess.User, v, collab)
	} else {
		// Sin acceso: vista previa y formas de conseguirlo.
		data["Locked"] = true
		if v.ForSale() {
			data["BuyURL"] = s.buyLink(sess.User, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	if v.IsAlbum() {
		if data["Locked"] == nil {
			photos, err := s.store.Photos(v.ID)
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			data["Photos"] = photos
		}
		s.render(w, r, "album.html", http.StatusOK, data)
		return
	}
	s.render(w, r, "player.html", http.StatusOK, data)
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
	code, inQuery := ticketFrom(r)
	if !s.ticketOK(w, r, code, id) {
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
	if strings.HasSuffix(file, ".ts") && !s.segLimiter.allow(sessionFrom(r).TokenHash, time.Now()) {
		s.suspect(sessionFrom(r).User.ID, suspKindThrottled)
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Demasiadas peticiones", http.StatusTooManyRequests)
		return
	}
	if strings.HasSuffix(file, ".m3u8") {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "private, no-store")
		if inQuery {
			// Reproductor nativo: cada dirección de la lista tiene que llevar el ticket.
			body, err := io.ReadAll(io.LimitReader(f, 4<<20))
			if err != nil {
				http.Error(w, "Error", http.StatusInternalServerError)
				return
			}
			io.WriteString(w, rewritePlaylist(string(body), code))
			return
		}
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
	code, inQuery := ticketFrom(r)
	if !s.ticketOK(w, r, code, id) {
		return
	}
	pt, _ := s.tickets.check(code, sessionFrom(r).TokenHash, id, s.store.Now())
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	if inQuery {
		// Solo el reproductor nativo de Apple recibe la clave tal cual: no puede quitar máscaras.
		if !appleNative(r) {
			s.suspect(sessionFrom(r).User.ID, suspKindNoTicket)
			http.Error(w, "No autorizado", http.StatusForbidden)
			return
		}
		w.Write(v.Key)
		return
	}
	out := make([]byte, len(v.Key))
	for i := range out {
		out[i] = v.Key[i] ^ pt.mask[i%len(pt.mask)]
	}
	w.Write(out)
}

// ticketOK comprueba el ticket de reproducción. Sin ticket es lo que hace un
// programa de descarga (se cuenta como sospechoso); con uno caducado, lo normal
// tras un rato o un reinicio del servidor: el reproductor recarga la página.
func (s *Server) ticketOK(w http.ResponseWriter, r *http.Request, code, video string) bool {
	sess := sessionFrom(r)
	if code == "" {
		s.suspect(sess.User.ID, suspKindNoTicket)
		http.Error(w, "No autorizado", http.StatusForbidden)
		return false
	}
	if _, ok := s.tickets.check(code, sess.TokenHash, video, s.store.Now()); !ok {
		http.Error(w, "Ticket caducado", http.StatusPreconditionFailed)
		return false
	}
	// La suscripción pudo terminar o la compra retirarse con la página abierta.
	if v, err := s.store.GetVideo(video); err != nil || !s.canWatchID(sess.User, v) {
		http.Error(w, "No autorizado", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	if _, err := s.store.GetVideo(id); err != nil || !s.mayList(sessionFrom(r).User, id) {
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
	// Se revalida (304 si no cambió): así se ven al momento las miniaturas rehechas.
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
