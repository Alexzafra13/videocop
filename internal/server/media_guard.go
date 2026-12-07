package server

import (
	"net/http"
	"sync"
	"time"
)

// navigatedDirectly indica que el navegador está abriendo un archivo de vídeo, una
// clave o una miniatura como página (pegando la dirección, «Abrir en pestaña nueva»…).
// El reproductor siempre los pide desde dentro de la web, nunca así.
func navigatedDirectly(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "document", "iframe", "frame", "embed", "object":
		return true
	}
	return false
}

// segLimiter limita el ritmo al que una sesión puede pedir trozos de vídeo
// (cubo de fichas). Reproducir, saltar y cambiar de calidad cabe de sobra; un
// programa que intenta descargar el vídeo entero de golpe se queda frenado.
type segLimiter struct {
	mu    sync.Mutex
	burst float64       // trozos que se pueden pedir seguidos
	every time.Duration // cada cuánto se recupera uno
	m     map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newSegLimiter(burst int, every time.Duration) *segLimiter {
	return &segLimiter{burst: float64(burst), every: every, m: map[string]*bucket{}}
}

func (l *segLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.m[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.m[key] = b
	}
	b.tokens += float64(now.Sub(b.last)) / float64(l.every)
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *segLimiter) cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-30 * time.Minute)
	for k, b := range l.m {
		if b.last.Before(cut) {
			delete(l.m, k)
		}
	}
}
