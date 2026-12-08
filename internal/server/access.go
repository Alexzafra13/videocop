package server

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"plataforma/internal/store"
)

// Acceso por vídeo. Cada vídeo puede estar incluido en la suscripción, solo a
// la venta o ambas cosas. Una cuenta lo puede ver si:
//   - el vídeo entra en la suscripción y la suya está vigente, o
//   - el vídeo está a la venta y lo ha comprado, o
//   - es colaborador de ese vídeo.
// Quien no puede verlo ve su vista previa y cómo conseguirlo.

func (s *Server) canWatch(u *store.User, v *store.Video, owned, collab bool) bool {
	if u.IsAdmin {
		return true
	}
	if u.Disabled {
		return false
	}
	return collab || (v.InSubscription() && u.Subscribed(s.store.Now())) || (v.ForSale() && owned)
}

// canWatchID consulta la compra y la colaboración solo si hace falta.
func (s *Server) canWatchID(u *store.User, v *store.Video) bool {
	if s.canWatch(u, v, false, false) {
		return true
	}
	if u.Disabled {
		return false
	}
	if u.IsCollab() && s.store.IsCollaborator(u.ID, v.ID) {
		return true
	}
	return v.ForSale() && s.store.HasPurchase(u.ID, v.ID)
}

// Un colaborador (creador) solo ve los vídeos en los que participa: los de
// otros creadores no le aparecen en la galería ni puede abrirlos.

// visibleTo filtra la lista de vídeos que puede ver la cuenta.
func (s *Server) visibleTo(u *store.User, videos []*store.Video) ([]*store.Video, error) {
	if !u.IsCollab() {
		return videos, nil
	}
	mine, err := s.store.CollabShares(u.ID)
	if err != nil {
		return nil, err
	}
	out := videos[:0:0]
	for _, v := range videos {
		if _, ok := mine[v.ID]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// mayList indica si la cuenta puede ver que el vídeo existe (página, miniatura, vista previa).
func (s *Server) mayList(u *store.User, videoID string) bool {
	if u.IsAdmin {
		return true
	}
	if v, err := s.store.GetVideo(videoID); err == nil && !v.Published(s.store.Now()) {
		return false // programado para más adelante
	}
	return !u.IsCollab() || s.store.IsCollaborator(u.ID, videoID)
}

// card es un vídeo tal como lo ve una cuenta concreta.
type card struct {
	*store.Video
	Locked bool // no lo puede ver todavía
	Owned  bool // lo ha comprado
	Collab bool // participa como colaborador

	Fav      bool // marcado como favorito
	Progress int  // porcentaje visto, si lo empezó (0 = no)
}

func (s *Server) cards(u *store.User, videos []*store.Video) ([]card, error) {
	owned := map[string]bool{}
	collab := map[string]int{}
	if !u.IsAdmin {
		var err error
		if owned, err = s.store.PurchasedIDs(u.ID); err != nil {
			return nil, err
		}
		if u.IsCollab() {
			if collab, err = s.store.CollabShares(u.ID); err != nil {
				return nil, err
			}
		}
	}
	favs, err := s.store.Favorites(u.ID)
	if err != nil {
		return nil, err
	}
	pos, _, err := s.store.Progress(u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]card, len(videos))
	for i, v := range videos {
		_, isCollab := collab[v.ID]
		out[i] = card{Video: v, Owned: owned[v.ID], Collab: isCollab, Locked: !s.canWatch(u, v, owned[v.ID], isCollab), Fav: favs[v.ID]}
		if p := pos[v.ID]; p > 0 && v.Duration > 0 {
			out[i].Progress = max(2, min(98, int(p*100/v.Duration)))
		}
	}
	return out, nil
}

// precio da formato a un precio en céntimos: 999 → «9,99 €», 1000 → «10 €».
func precio(cents int) string {
	if cents%100 == 0 {
		return strconv.Itoa(cents/100) + " €"
	}
	c := strconv.Itoa(cents % 100)
	if len(c) == 1 {
		c = "0" + c
	}
	return strconv.Itoa(cents/100) + "," + c + " €"
}

// parsePrice lee un precio escrito a mano («9,99», «9.99 €», «10») en céntimos.
func parsePrice(in string) (int, bool) {
	in = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(in), "€"))
	in = strings.ReplaceAll(in, ",", ".")
	if in == "" {
		return 0, false
	}
	euros, cents, hasDec := strings.Cut(in, ".")
	if len(euros) == 0 || len(euros) > 5 || (hasDec && (len(cents) == 0 || len(cents) > 2)) {
		return 0, false
	}
	e, err := strconv.Atoi(euros)
	if err != nil || e < 0 {
		return 0, false
	}
	c := 0
	if hasDec {
		if len(cents) == 1 {
			cents += "0"
		}
		if c, err = strconv.Atoi(cents); err != nil || c < 0 {
			return 0, false
		}
	}
	total := e*100 + c
	return total, total > 0
}

// buyLink: mensaje del suscriptor al creador para comprar un vídeo.
func (s *Server) buyLink(u *store.User, v *store.Video) string {
	wa := s.whatsappNumber()
	if wa == "" {
		return ""
	}
	text := "Hola, soy " + u.Username + ". Me gustaría comprar el vídeo «" + v.Title + "» (" + precio(v.PriceCents) + ") de " + s.site() + "."
	return waLink(wa, text)
}

// handlePreview sirve el clip de vista previa (sin cifrar, corto) a cualquier
// cuenta activa: es el escaparate de lo que aún no tiene.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	v, err := s.store.GetVideo(id)
	if err != nil || !v.Ready() || !v.PreviewReady || !s.mayList(sessionFrom(r).User, id) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(s.worker.PreviewPath(id))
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
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, max-age=600")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
