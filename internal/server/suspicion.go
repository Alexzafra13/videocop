package server

import (
	"sync"
	"time"
)

// Detección de intentos de descarga.
//
// El reproductor de la web siempre pide el vídeo con su ticket y a un ritmo
// normal. Si una cuenta pide trozos o la clave sin ticket (lo que hace un
// programa de descarga usando la cookie de la sesión) o se topa una y otra vez
// con el freno de velocidad, se anota un aviso en la cuenta para que el
// administrador lo vea en el panel y decida.

const (
	suspWindow     = 10 * time.Minute
	suspNoTicket   = 1  // el reproductor de la web nunca pide nada sin ticket
	suspThrottled  = 30 // frenazos dentro de la ventana
	suspRenotify   = time.Hour
	alertNoTicket  = "Ha intentado descargar los vídeos con un programa externo"
	alertThrottled = "Pide los vídeos mucho más rápido de lo normal (posible descarga)"
)

type suspKind int

const (
	suspKindNoTicket suspKind = iota
	suspKindThrottled
)

type suspCounter struct {
	start     time.Time
	noTicket  int
	throttled int
	flagged   time.Time
}

type suspicion struct {
	mu sync.Mutex
	m  map[int64]*suspCounter
}

func newSuspicion() *suspicion { return &suspicion{m: map[int64]*suspCounter{}} }

// report cuenta un evento y devuelve el aviso a guardar, o "" si todavía no toca.
func (s *suspicion) report(user int64, kind suspKind, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.m[user]
	if !ok {
		c = &suspCounter{start: now}
		s.m[user] = c
	}
	if now.Sub(c.start) > suspWindow {
		c.start, c.noTicket, c.throttled = now, 0, 0
	}
	switch kind {
	case suspKindNoTicket:
		c.noTicket++
	case suspKindThrottled:
		c.throttled++
	}
	var alert string
	switch {
	case c.noTicket >= suspNoTicket:
		alert = alertNoTicket
	case c.throttled >= suspThrottled:
		alert = alertThrottled
	default:
		return ""
	}
	if !c.flagged.IsZero() && now.Sub(c.flagged) < suspRenotify {
		return ""
	}
	c.flagged = now
	return alert
}

func (s *suspicion) cleanup(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, c := range s.m {
		if now.Sub(c.start) > suspWindow && now.Sub(c.flagged) > suspRenotify {
			delete(s.m, k)
		}
	}
}

// suspect anota el evento y, si toca, guarda el aviso en la cuenta.
func (srv *Server) suspect(user int64, kind suspKind) {
	now := srv.store.Now()
	alert := srv.susp.report(user, kind, now)
	if alert == "" {
		return
	}
	if err := srv.store.SetAlert(user, alert, now); err != nil {
		srv.log.Error("no se pudo guardar el aviso", "err", err)
		return
	}
	srv.log.Warn("actividad sospechosa", "usuario", user, "aviso", alert)
}
