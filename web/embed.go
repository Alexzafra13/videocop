// Package web contiene las plantillas y archivos estáticos, incrustados en el ejecutable.
package web

import "embed"

//go:embed templates static
var FS embed.FS
