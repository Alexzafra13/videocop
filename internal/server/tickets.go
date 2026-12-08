package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Tickets de reproducción.
//
// Cada vez que alguien abre la página de un vídeo se le da un ticket: un código
// aleatorio ligado a su sesión y a ese vídeo, más una máscara secreta. Sin el
// ticket, las listas, los trozos y la clave del vídeo no se entregan, aunque la
// sesión sea válida. Y la clave sale «enmascarada»: solo el reproductor de la web
// sabe quitar la máscara.
//
// Esto deja fuera a los programas y extensiones de descarga (ffmpeg, yt-dlp,
// «Video DownloadHelper»…), que copian la dirección del vídeo y la piden por su
// cuenta con la cookie de la sesión: no llevan el ticket, y aunque capturen la
// clave al vuelo, la que ven no sirve para descifrar nada.
//
// No es DRM: alguien con conocimientos que lea el código de la página puede
// reproducir lo que hace el reproductor. Por eso se combina con el freno de
// velocidad, el aviso de actividad sospechosa y la marca de agua.

const (
	ticketIdle = 2 * time.Hour  // caduca si no se usa en este tiempo
	ticketMax  = 12 * time.Hour // y como mucho dura esto
	ticketHdr  = "X-Play-Ticket"
)

type playTicket struct {
	sess    string // hash de la sesión
	video   string
	mask    [16]byte
	created time.Time
	last    time.Time
}

type ticketStore struct {
	mu sync.Mutex
	m  map[string]*playTicket
}

func newTicketStore() *ticketStore { return &ticketStore{m: map[string]*playTicket{}} }

// issue crea un ticket para la sesión y el vídeo. Devuelve el código y la
// máscara (ya mezclada con el código, para que no aparezca tal cual en la página).
func (t *ticketStore) issue(sess, video string, now time.Time) (code, mask string) {
	var raw [16]byte
	rand.Read(raw[:])
	pt := &playTicket{sess: sess, video: video, created: now, last: now}
	rand.Read(pt.mask[:])
	code = base64.RawURLEncoding.EncodeToString(raw[:])
	var mixed [16]byte
	for i := range mixed {
		mixed[i] = pt.mask[i] ^ raw[15-i]
	}
	t.mu.Lock()
	t.m[code] = pt
	t.mu.Unlock()
	return code, base64.RawURLEncoding.EncodeToString(mixed[:])
}

// check valida un ticket para esa sesión y ese vídeo y alarga su vida.
func (t *ticketStore) check(code, sess, video string, now time.Time) (*playTicket, bool) {
	if code == "" || len(code) > 64 {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	pt, ok := t.m[code]
	if !ok {
		return nil, false
	}
	if now.Sub(pt.last) > ticketIdle || now.Sub(pt.created) > ticketMax {
		delete(t.m, code)
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(pt.sess), []byte(sess)) != 1 || pt.video != video {
		return nil, false
	}
	pt.last = now
	return pt, true
}

func (t *ticketStore) cleanup(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, pt := range t.m {
		if now.Sub(pt.last) > ticketIdle || now.Sub(pt.created) > ticketMax {
			delete(t.m, k)
		}
	}
}

// ticketFrom saca el ticket de la petición: cabecera (reproductor de la web) o
// parámetro «t» (reproductor nativo de los iPhone antiguos, que no puede añadir
// cabeceras). Indica también si venía por parámetro.
func ticketFrom(r *http.Request) (code string, inQuery bool) {
	if c := r.Header.Get(ticketHdr); c != "" {
		return c, false
	}
	return r.URL.Query().Get("t"), true
}

// appleNative indica si la petición parece del reproductor nativo de Apple
// (Safari en iPhone/iPad/Mac), el único al que se le da la clave sin máscara.
func appleNative(r *http.Request) bool {
	ua := r.UserAgent()
	if strings.Contains(ua, "AppleCoreMedia") {
		return true
	}
	return (strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad") || strings.Contains(ua, "Macintosh")) &&
		strings.Contains(ua, "AppleWebKit") && !strings.Contains(ua, "Chrome/") && !strings.Contains(ua, "Firefox/")
}

// rewritePlaylist añade el ticket a cada dirección de una lista HLS, para el
// reproductor nativo. El reproductor de la web no lo necesita (usa la cabecera).
func rewritePlaylist(body, code string) string {
	q := "?t=" + code
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		switch {
		case l == "":
		case strings.HasPrefix(l, "#EXT-X-KEY:"):
			if a := strings.Index(l, `URI="`); a >= 0 {
				if b := strings.Index(l[a+5:], `"`); b >= 0 {
					end := a + 5 + b
					lines[i] = l[:end] + q + l[end:]
				}
			}
		case strings.HasPrefix(l, "#"):
		default:
			lines[i] = l + q
		}
	}
	return strings.Join(lines, "\n")
}
