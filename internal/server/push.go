package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"plataforma/internal/store"
)

// Notificaciones de contenido nuevo. Cada suscriptor las activa en su
// navegador (en iPhone, solo con la web instalada en la pantalla de inicio).
// Cuando un vídeo o una galería se publica (al terminar de procesarse, o al
// llegar su fecha si estaba programado), se avisa a quien puede verlo o
// comprarlo.

const (
	settingVAPID     = "vapid_key"
	settingPublicURL = "public_url"
	notifyGrace      = 10 * time.Minute // margen tras la subida para ponerle título o programarlo
	notifyEvery      = time.Minute
)

// vapid devuelve las claves del servidor, creándolas la primera vez.
func (s *Server) vapid() (*vapidKeys, error) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	if s.pushKeys != nil {
		return s.pushKeys, nil
	}
	saved := s.store.GetSetting(settingVAPID, "")
	if saved == "" {
		var err error
		if saved, err = newVAPID(); err != nil {
			return nil, err
		}
		if err := s.store.SetSetting(settingVAPID, saved); err != nil {
			return nil, err
		}
	}
	k, err := parseVAPID(saved)
	if err != nil {
		return nil, err
	}
	s.pushKeys = k
	return k, nil
}

// pushSubject: el contacto que se manda a los servicios de avisos (la dirección de la web).
func (s *Server) pushSubject() string {
	if u := s.store.GetSetting(settingPublicURL, ""); strings.HasPrefix(u, "https://") {
		return u
	}
	return "mailto:avisos@example.com"
}

func (s *Server) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.staticFS, "sw.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

func (s *Server) handlePushKey(w http.ResponseWriter, r *http.Request) {
	k, err := s.vapid()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]string{"key": k.public})
}

// validEndpoint: solo direcciones https de un tamaño razonable.
func validEndpoint(e string) bool {
	u, err := url.Parse(e)
	return err == nil && u.Scheme == "https" && u.Host != "" && len(e) <= 1000
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	u := sessionFrom(r).User
	sub := store.PushSub{
		Endpoint: strings.TrimSpace(r.PostFormValue("endpoint")),
		UserID:   u.ID,
		P256dh:   strings.TrimSpace(r.PostFormValue("p256dh")),
		Auth:     strings.TrimSpace(r.PostFormValue("auth")),
	}
	pub, err1 := decodeB64(sub.P256dh)
	auth, err2 := decodeB64(sub.Auth)
	if u.IsAdmin || !validEndpoint(sub.Endpoint) || err1 != nil || len(pub) != 65 || err2 != nil || len(auth) != 16 {
		http.Error(w, "Suscripción no válida", http.StatusBadRequest)
		return
	}
	if err := s.store.AddPushSub(sub); err != nil {
		s.serverError(w, r, err)
		return
	}
	if base := s.baseURL(r); strings.HasPrefix(base, "https://") && s.store.GetSetting(settingPublicURL, "") != base {
		s.store.SetSetting(settingPublicURL, base)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeletePushSub(r.PostFormValue("endpoint"), sessionFrom(r).User.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RunNotifier revisa cada minuto si hay algo nuevo que anunciar.
func (s *Server) RunNotifier(ctx context.Context) {
	t := time.NewTicker(notifyEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.notifyNew(ctx)
		}
	}
}

type pushMessage struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

// wantsNotice: si a la cuenta le interesa saber que ha salido este vídeo
// (puede verlo, o puede comprarlo).
func (s *Server) wantsNotice(u *store.User, v *store.Video) bool {
	switch {
	case u.IsAdmin || u.Disabled:
		return false
	case u.IsCollab():
		return s.store.IsCollaborator(u.ID, v.ID)
	}
	return s.canWatch(u, v, false, false) || v.ForSale()
}

// notifyNew anuncia lo publicado que aún no se había anunciado.
func (s *Server) notifyNew(ctx context.Context) {
	vids, err := s.store.VideosToNotify(notifyGrace)
	if err != nil || len(vids) == 0 {
		if err != nil {
			s.log.Error("avisos: no se pudo leer lo nuevo", "err", err)
		}
		return
	}
	// Se marca antes de enviar: mejor perder un aviso que repetirlo.
	for _, v := range vids {
		if err := s.store.MarkNotified(v.ID); err != nil {
			s.log.Error("avisos: no se pudo marcar", "err", err)
			return
		}
	}
	subs, err := s.store.PushSubs()
	if err != nil || len(subs) == 0 {
		return
	}
	keys, err := s.vapid()
	if err != nil {
		s.log.Error("avisos: claves", "err", err)
		return
	}
	users := map[int64]*store.User{}
	sent, gone := 0, 0
	for _, sub := range subs {
		u, ok := users[sub.UserID]
		if !ok {
			u, _ = s.store.GetUser(sub.UserID)
			users[sub.UserID] = u
		}
		if u == nil {
			continue
		}
		var mine []*store.Video
		for _, v := range vids {
			if s.wantsNotice(u, v) {
				mine = append(mine, v)
			}
		}
		if len(mine) == 0 {
			continue
		}
		payload, _ := json.Marshal(s.noticeFor(mine))
		err := sendPush(ctx, s.pushClient, keys, s.pushSubject(), sub.Endpoint, sub.P256dh, sub.Auth, payload)
		switch {
		case errors.Is(err, errGone):
			s.store.DeletePushSub(sub.Endpoint, 0)
			gone++
		case err != nil:
			s.log.Warn("avisos: no se pudo enviar", "err", err)
		default:
			sent++
		}
	}
	s.log.Info("avisos de contenido nuevo", "publicados", len(vids), "enviados", sent, "caducados", gone)
}

// noticeFor redacta el aviso: uno solo aunque haya varias novedades.
func (s *Server) noticeFor(vids []*store.Video) pushMessage {
	if len(vids) == 1 {
		v := vids[0]
		what := "Nuevo vídeo"
		if v.IsAlbum() {
			what = "Nueva galería"
		}
		return pushMessage{Title: s.site(), Body: what + ": " + v.Title, URL: "/v/" + v.ID, Tag: v.ID}
	}
	return pushMessage{Title: s.site(), Body: strconv.Itoa(len(vids)) + " novedades: " + vids[len(vids)-1].Title + " y más", URL: "/", Tag: "novedades"}
}
