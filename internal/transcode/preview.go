package transcode

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Vistas previas: un clip corto (unos segundos), en calidad media y sin cifrar,
// que ve quien todavía no tiene acceso al vídeo. Se sacan del propio HLS
// cifrado, así funcionan aunque no se guarden los originales.

func (w *Worker) PreviewPath(id string) string { return filepath.Join(w.VideoDir(id), "preview.mp4") }

// RequestPreview (re)genera la vista previa de un vídeo en segundo plano, de una
// en una para no cargar el servidor.
func (w *Worker) RequestPreview(id string) {
	go func() {
		w.previewMu.Lock()
		defer w.previewMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := w.makePreview(ctx, id); err != nil {
			w.log.Warn("no se pudo crear la vista previa", "id", id, "err", err)
		}
	}()
}

func (w *Worker) makePreview(ctx context.Context, id string) error {
	v, err := w.store.GetVideo(id)
	if err != nil || !v.Ready() {
		return nil // borrado o sin convertir
	}
	start, length := v.PreviewAt()
	dst := w.PreviewPath(id)
	if length <= 0 {
		os.Remove(dst)
		return w.store.SetPreviewReady(id, false)
	}

	// La variante de más calidad es la primera (v0).
	src := filepath.Join(w.HLSDir(id), "v0", "index.m3u8")
	pl, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(filepath.Join(w.dataDir, "tmp"), "prev-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	keyFile := filepath.Join(tmpDir, "key")
	if err := os.WriteFile(keyFile, v.Key, 0o600); err != nil {
		return err
	}
	// Copia de la lista con la clave local y rutas absolutas a los trozos.
	segDir := filepath.Dir(src)
	lines := strings.Split(string(pl), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		switch {
		case strings.HasPrefix(l, "#EXT-X-KEY:"):
			if a := strings.Index(l, `URI="`); a >= 0 {
				if b := strings.Index(l[a+5:], `"`); b >= 0 {
					lines[i] = l[:a+5] + keyFile + l[a+5+b:]
				}
			}
		case l != "" && !strings.HasPrefix(l, "#"):
			lines[i] = filepath.Join(segDir, filepath.Base(l))
		}
	}
	local := filepath.Join(tmpDir, "index.m3u8")
	if err := os.WriteFile(local, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		return err
	}

	out := filepath.Join(tmpDir, "preview.mp4")
	args := []string{"-hide_banner", "-nostdin", "-y",
		"-allowed_extensions", "ALL", "-protocol_whitelist", "file,crypto,data",
		"-ss", strconv.FormatFloat(start, 'f', 2, 64), "-i", local,
		"-t", strconv.FormatFloat(length, 'f', 2, 64),
		"-vf", "scale=w='if(gt(iw,ih),-2,480)':h='if(gt(iw,ih),480,-2)'",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "96k", "-ac", "2",
		"-movflags", "+faststart", out}
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, lastLines(string(b), 3))
	}
	// Si mientras tanto cambiaron los ajustes de la vista previa, se deja para la
	// siguiente petición (que ya está en camino).
	if cur, err := w.store.GetVideo(id); err != nil || cur.PreviewStart != v.PreviewStart || cur.PreviewLen != v.PreviewLen {
		return nil
	}
	if err := os.Rename(out, dst); err != nil {
		return err
	}
	return w.store.SetPreviewReady(id, true)
}
