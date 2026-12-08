package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
)

// Modo app: con el manifiesto y los iconos, «Añadir a pantalla de inicio» abre la
// web a pantalla completa, sin la barra del navegador, como una app más.

const themeColor = "#09090B"

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	name := s.site()
	short := []rune(name)
	if len(short) > 12 {
		short = short[:12]
	}
	m := map[string]any{
		"name":             name,
		"short_name":       string(short),
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"orientation":      "any",
		"background_color": themeColor,
		"theme_color":      themeColor,
		"lang":             "es",
		"icons": []map[string]string{
			{"src": "/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
			{"src": "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
			{"src": "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
		},
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(m)
}

func (s *Server) iconHandler(size int) http.HandlerFunc {
	data := renderIcon(size)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=604800")
		w.Write(data)
	}
}

// renderIcon dibuja el icono: fondo oscuro con un degradado del color de la marca y
// un botón de reproducción. Ocupa todo el cuadrado (el sistema redondea las esquinas).
func renderIcon(size int) []byte {
	// Como la «o» del logo: aro blanco con un triángulo de reproducción rosa,
	// sobre fondo casi negro con un brillo rosa suave detrás.
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fs := float64(size)
	c := fs / 2
	rOut, rIn := 0.36*fs, 0.29*fs
	ax, ay := 0.43*fs, 0.37*fs
	bx, by := 0.43*fs, 0.63*fs
	cx, cy := 0.65*fs, 0.50*fs
	inTri := func(x, y float64) bool {
		d1 := (x-bx)*(ay-by) - (ax-bx)*(y-by)
		d2 := (x-cx)*(by-cy) - (bx-cx)*(y-cy)
		d3 := (x-ax)*(cy-ay) - (cx-ax)*(y-ay)
		neg := d1 < 0 || d2 < 0 || d3 < 0
		pos := d1 > 0 || d2 > 0 || d3 > 0
		return !(neg && pos)
	}
	const ss = 4 // submuestreo para suavizar los bordes
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			glow := math.Max(0, 1-math.Hypot(float64(px)-c, float64(py)-c)/(0.62*fs))
			glow *= glow
			br, bg, bb := 9+(247-9)*0.38*glow, 9+(13-9)*0.38*glow, 11+(125-11)*0.38*glow
			ring, tri := 0.0, 0.0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(px) + (float64(sx)+0.5)/ss
					y := float64(py) + (float64(sy)+0.5)/ss
					d := math.Hypot(x-c, y-c)
					if d <= rOut && d >= rIn {
						ring++
					} else if inTri(x, y) {
						tri++
					}
				}
			}
			ring /= ss * ss
			tri /= ss * ss
			// Triángulo con un degradado vertical rosa claro → magenta.
			t := math.Min(1, math.Max(0, (float64(py)-ay)/(by-ay)))
			tr, tg, tb := lerp(255, 214, t), lerp(40, 0, t), lerp(150, 104, t)
			r := br*(1-ring-tri) + 255*ring + tr*tri
			g := bg*(1-ring-tri) + 255*ring + tg*tri
			b := bb*(1-ring-tri) + 255*ring + tb*tri
			img.SetNRGBA(px, py, color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
