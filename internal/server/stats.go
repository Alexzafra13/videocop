package server

import (
	"sort"
	"time"

	"plataforma/internal/store"
)

// Estadísticas de vistas de los vídeos.

func (s *Server) day(t time.Time) string { return t.In(s.cfg.Location).Format("2006-01-02") }

// countView anota una vista si quien mira es un suscriptor o comprador.
func (s *Server) countView(u *store.User, v *store.Video, collab bool) {
	if u.IsAdmin || collab {
		return
	}
	s.store.AddView(v.ID, u.ID, s.day(s.store.Now()))
}

type videoStat struct {
	*store.Video
	store.ViewStat
}

// viewStats devuelve las vistas por vídeo (las recientes, de los últimos 30 días).
func (s *Server) viewStats() (map[string]store.ViewStat, error) {
	return s.store.ViewStats(s.day(s.store.Now().AddDate(0, 0, -29)))
}

// videoStats devuelve los vídeos publicados ordenados por vistas de los últimos 30 días.
func (s *Server) videoStats() ([]videoStat, error) {
	videos, err := s.store.ListVideos(true, false)
	if err != nil {
		return nil, err
	}
	m, err := s.viewStats()
	if err != nil {
		return nil, err
	}
	out := make([]videoStat, 0, len(videos))
	for _, v := range videos {
		out = append(out, videoStat{Video: v, ViewStat: m[v.ID]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Recent != out[j].Recent {
			return out[i].Recent > out[j].Recent
		}
		return out[i].Views > out[j].Views
	})
	return out, nil
}
