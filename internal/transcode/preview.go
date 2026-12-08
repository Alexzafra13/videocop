package transcode

import (
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"plataforma/internal/store"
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

// localPlaylist copia la lista HLS de más calidad (v0) a un directorio temporal
// con la clave en un archivo local, para que FFmpeg pueda leer el vídeo cifrado.
func (w *Worker) localPlaylist(v *store.Video) (string, func(), error) {
	src := filepath.Join(w.HLSDir(v.ID), "v0", "index.m3u8")
	pl, err := os.ReadFile(src)
	if err != nil {
		return "", nil, err
	}
	tmpDir, err := os.MkdirTemp(filepath.Join(w.dataDir, "tmp"), "hls-")
	if err != nil {
		return "", nil, err
	}
	// Rutas absolutas: FFmpeg resuelve las relativas desde la carpeta de la lista.
	if abs, err := filepath.Abs(tmpDir); err == nil {
		tmpDir = abs
	}
	if abs, err := filepath.Abs(src); err == nil {
		src = abs
	}
	cleanup := func() { os.RemoveAll(tmpDir) }
	keyFile := filepath.Join(tmpDir, "key")
	if err := os.WriteFile(keyFile, v.Key, 0o600); err != nil {
		cleanup()
		return "", nil, err
	}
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
		cleanup()
		return "", nil, err
	}
	return local, cleanup, nil
}

var hlsInput = []string{"-allowed_extensions", "ALL", "-protocol_whitelist", "file,crypto,data"}

// thumbUpToDate indica si la miniatura ya tiene el tamaño actual.
func (w *Worker) thumbUpToDate(id string) bool {
	f, err := os.Open(w.ThumbPath(id))
	if err != nil {
		return false
	}
	defer f.Close()
	c, err := jpeg.DecodeConfig(f)
	return err == nil && c.Width == ThumbW && c.Height == ThumbH
}

// RequestThumb rehace la miniatura a partir del vídeo ya convertido, en segundo plano.
func (w *Worker) RequestThumb(id string) {
	go func() {
		w.previewMu.Lock()
		defer w.previewMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		v, err := w.store.GetVideo(id)
		if err != nil || !v.Ready() || v.IsAlbum() {
			return
		}
		local, cleanup, err := w.localPlaylist(v)
		if err != nil {
			w.log.Warn("no se pudo rehacer la miniatura", "id", id, "err", err)
			return
		}
		defer cleanup()
		tmp := filepath.Join(filepath.Dir(local), "thumb.jpg")
		if err := makeThumb(ctx, local, tmp, v.Duration, hlsInput...); err != nil {
			w.log.Warn("no se pudo rehacer la miniatura", "id", id, "err", err)
			return
		}
		if err := os.Rename(tmp, w.ThumbPath(id)); err != nil {
			w.log.Warn("no se pudo guardar la miniatura", "id", id, "err", err)
			return
		}
		w.log.Info("miniatura actualizada", "id", id)
	}()
}

// ThumbAt rehace la miniatura con el fotograma del segundo at (lo elige el administrador).
func (w *Worker) ThumbAt(id string, at float64) error {
	w.previewMu.Lock()
	defer w.previewMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	v, err := w.store.GetVideo(id)
	if err != nil || !v.Ready() || v.IsAlbum() {
		return errors.New("el vídeo no está listo")
	}
	if at < 0 || at > v.Duration {
		at = v.Duration / 2
	}
	local, cleanup, err := w.localPlaylist(v)
	if err != nil {
		return err
	}
	defer cleanup()
	tmp := filepath.Join(filepath.Dir(local), "thumb.jpg")
	if err := makeThumbAt(ctx, local, tmp, at, hlsInput...); err != nil {
		return err
	}
	return os.Rename(tmp, w.ThumbPath(id))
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

	local, cleanup, err := w.localPlaylist(v)
	if err != nil {
		return err
	}
	defer cleanup()
	tmpDir := filepath.Dir(local)

	out := filepath.Join(tmpDir, "preview.mp4")
	args := append([]string{"-hide_banner", "-nostdin", "-y"}, hlsInput...)
	args = append(args,
		"-ss", strconv.FormatFloat(start, 'f', 2, 64), "-i", local,
		"-t", strconv.FormatFloat(length, 'f', 2, 64),
		"-vf", "scale=w='if(gt(iw,ih),-2,480)':h='if(gt(iw,ih),480,-2)'",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "96k", "-ac", "2",
		"-movflags", "+faststart", out)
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
