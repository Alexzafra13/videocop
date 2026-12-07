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
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fs := float64(size)
	// Triángulo de reproducción, algo desplazado a la derecha para que se vea centrado.
	ax, ay := 0.40*fs, 0.31*fs
	bx, by := 0.40*fs, 0.69*fs
	cx, cy := 0.71*fs, 0.50*fs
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
			// Fondo: degradado diagonal rosa → coral sobre casi negro, más intenso abajo a la izquierda.
			t := (float64(px) + (fs - float64(py))) / (2 * fs)
			glow := math.Max(0, 1-math.Hypot(float64(px)-0.2*fs, float64(py)-0.85*fs)/(1.1*fs))
			r := lerp(255, 255, t)
			g := lerp(77, 138, t)
			b := lerp(122, 92, t)
			k := 0.55 + 0.45*glow
			br, bg, bb := 9+(r-9)*k, 9+(g-9)*k, 11+(b-11)*k
			cover := 0.0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					if inTri(float64(px)+(float64(sx)+0.5)/ss, float64(py)+(float64(sy)+0.5)/ss) {
						cover++
					}
				}
			}
			cover /= ss * ss
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(br + (255-br)*cover),
				G: uint8(bg + (255-bg)*cover),
				B: uint8(bb + (255-bb)*cover),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
