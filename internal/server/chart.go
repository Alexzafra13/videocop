package server

import (
	"fmt"
	"html"
	"html/template"
	"strings"
)

// incomeChart dibuja en SVG (sin estilos en línea, por la CSP) las barras de los
// últimos meses: suscripciones abajo y ventas sueltas encima. Cada mes enlaza a su
// detalle y muestra las cifras al pasar por encima.
func incomeChart(rows []*monthRow, selected string) template.HTML {
	const (
		w, h   = 600.0, 160.0
		top    = 4.0
		bottom = 0.0
		gap    = 2.0
	)
	max := 0
	for _, m := range rows {
		if m.Total > max {
			max = m.Total
		}
	}
	if max == 0 {
		return ""
	}
	plotH := h - top - bottom
	slot := w / float64(len(rows))
	barW := slot * 0.56
	var b strings.Builder
	// El SVG se estira al ancho disponible (preserveAspectRatio="none") con alto fijo;
	// los textos van en HTML para que no cambien de tamaño.
	fmt.Fprintf(&b, `<span class="chart-max">%s</span>`, html.EscapeString(precio(max)))
	fmt.Fprintf(&b, `<svg class="chart" viewBox="0 0 %.0f %.0f" preserveAspectRatio="none" role="img" aria-label="Ingresos de los últimos %d meses">`, w, h, len(rows))
	fmt.Fprintf(&b, `<line class="chart-grid" x1="0" x2="%.0f" y1="%.1f" y2="%.1f" vector-effect="non-scaling-stroke"/>`, w, top, top)
	fmt.Fprintf(&b, `<line class="chart-base" x1="0" x2="%.0f" y1="%.1f" y2="%.1f" vector-effect="non-scaling-stroke"/>`, w, h-0.5, h-0.5)
	var labels strings.Builder
	// Del más antiguo al actual, de izquierda a derecha.
	for i := len(rows) - 1; i >= 0; i-- {
		m := rows[i]
		x := slot*float64(len(rows)-1-i) + (slot-barW)/2
		base := h - bottom
		subsH := plotH * float64(m.Subs) / float64(max)
		salesH := plotH * float64(m.Sales) / float64(max)
		cls := "chart-col"
		if m.Key == selected {
			cls += " on"
		}
		tip := fmt.Sprintf("%s: %s en suscripciones · %s en ventas · %s en total", m.Label, precio(m.Subs), precio(m.Sales), precio(m.Total))
		fmt.Fprintf(&b, `<a href="/admin/ingresos?mes=%s#movimientos" class="%s"><title>%s</title>`, m.Key, cls, html.EscapeString(tip))
		fmt.Fprintf(&b, `<rect class="chart-hit" x="%.1f" y="0" width="%.1f" height="%.0f"/>`, slot*float64(len(rows)-1-i), slot, h)
		if subsH > 0 {
			fmt.Fprintf(&b, `<path class="chart-subs" d="%s"/>`, barPath(x, base-subsH, barW, subsH, salesH == 0))
		}
		if salesH > 0 {
			y := base - subsH - salesH
			hh := salesH
			if subsH > 0 {
				hh -= gap // separación de 2 px entre los dos tramos
			}
			if hh > 0.5 {
				fmt.Fprintf(&b, `<path class="chart-sales" d="%s"/>`, barPath(x, y, barW, hh, true))
			}
		}
		label := m.Label
		if sp := strings.IndexByte(label, ' '); sp > 0 {
			label = label[:sp]
		}
		if r := []rune(label); len(r) > 3 {
			label = string(r[:3])
		}
		b.WriteString(`</a>`)
		on := ""
		if m.Key == selected {
			on = ` class="on"`
		}
		fmt.Fprintf(&labels, `<span%s>%s</span>`, on, html.EscapeString(label))
	}
	b.WriteString(`</svg><div class="chart-x">` + labels.String() + `</div>`)
	return template.HTML(b.String())
}

// barPath: rectángulo con las esquinas de arriba redondeadas (4 px) si es el extremo de la barra.
func barPath(x, y, w, h float64, round bool) string {
	r := 4.0
	if !round || h < r {
		return fmt.Sprintf("M%.1f %.1fh%.1fv%.1fh%.1fz", x, y, w, h, -w)
	}
	return fmt.Sprintf("M%.1f %.1fv%.1fq0 %.1f %.1f %.1fh%.1fq%.1f 0 %.1f %.1fv%.1fz",
		x, y+h, -(h - r), -r, r, -r, w-2*r, r, r, r, h-r)
}
