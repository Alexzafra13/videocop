// Package transcode convierte los vídeos subidos a HLS cifrado con AES-128
// en varias calidades, usando FFmpeg. Procesa un vídeo cada vez.
package transcode

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"plataforma/internal/store"
)

type Worker struct {
	store    *store.Store
	dataDir  string
	preset   string
	keepOrig bool
	log      *slog.Logger

	queue chan string

	mu      sync.Mutex
	cancels map[string]context.CancelFunc

	previewMu sync.Mutex // las vistas previas se generan de una en una
}

func New(st *store.Store, dataDir, preset string, keepOriginals bool, log *slog.Logger) *Worker {
	return &Worker{
		store:    st,
		dataDir:  dataDir,
		preset:   preset,
		keepOrig: keepOriginals,
		log:      log,
		queue:    make(chan string, 1024),
		cancels:  map[string]context.CancelFunc{},
	}
}

// ---------- rutas en disco ----------

func (w *Worker) UploadPath(id string) string {
	return filepath.Join(w.dataDir, "uploads", id+".upload")
}
func (w *Worker) VideoDir(id string) string  { return filepath.Join(w.dataDir, "videos", id) }
func (w *Worker) HLSDir(id string) string    { return filepath.Join(w.VideoDir(id), "hls") }
func (w *Worker) ThumbPath(id string) string { return filepath.Join(w.VideoDir(id), "thumb.jpg") }
func (w *Worker) OriginalPath(id, sourceName string) string {
	ext := strings.ToLower(filepath.Ext(sourceName))
	if len(ext) > 6 || strings.ContainsAny(ext, `/\`) {
		ext = ""
	}
	return filepath.Join(w.dataDir, "originals", id+ext)
}

// PrepareDirs crea las carpetas necesarias y limpia restos de subidas interrumpidas.
func PrepareDirs(dataDir string) error {
	for _, d := range []string{"uploads", "videos", "originals", "tmp"} {
		if err := os.MkdirAll(filepath.Join(dataDir, d), 0o750); err != nil {
			return err
		}
	}
	parts, _ := filepath.Glob(filepath.Join(dataDir, "uploads", "*.part"))
	for _, p := range parts {
		os.Remove(p)
	}
	tmps, _ := filepath.Glob(filepath.Join(dataDir, "tmp", "*"))
	for _, p := range tmps {
		os.RemoveAll(p)
	}
	return nil
}

// ---------- cola ----------

// Start pone en cola los vídeos pendientes y procesa la cola hasta que ctx termine.
func (w *Worker) Start(ctx context.Context) {
	pending, err := w.store.PendingVideos()
	if err != nil {
		w.log.Error("leyendo vídeos pendientes", "err", err)
	}
	for _, v := range pending {
		w.Enqueue(v.ID)
	}
	// Vistas previas que faltan (vídeos de antes de esta función o generación interrumpida).
	if ready, err := w.store.ListVideos(true, true); err == nil {
		for _, v := range ready {
			if v.IsAlbum() {
				continue // las galerías hacen su portada al subir las fotos
			}
			if !v.PreviewReady && v.PreviewLen > 0 {
				w.RequestPreview(v.ID)
			}
			// Miniaturas de versiones anteriores (640 px, sin ajustar a 16:9).
			if !w.thumbUpToDate(v.ID) {
				w.RequestThumb(v.ID)
			}
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case id := <-w.queue:
				w.process(ctx, id)
			}
		}
	}()
}

func (w *Worker) Enqueue(id string) {
	select {
	case w.queue <- id:
	default:
		go func() { w.queue <- id }()
	}
}

// Cancel detiene la conversión de un vídeo si está en curso.
func (w *Worker) Cancel(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c, ok := w.cancels[id]; ok {
		c()
	}
}

// Remove borra todos los archivos de un vídeo.
func (w *Worker) Remove(id, sourceName string) {
	w.Cancel(id)
	os.RemoveAll(w.VideoDir(id))
	os.Remove(w.UploadPath(id))
	os.Remove(w.OriginalPath(id, sourceName))
}

func (w *Worker) process(parent context.Context, id string) {
	v, err := w.store.GetVideo(id)
	if err != nil || (v.Status != store.StatusQueued && v.Status != store.StatusProcessing) {
		return // borrado o ya procesado
	}
	ctx, cancel := context.WithCancel(parent)
	w.mu.Lock()
	w.cancels[id] = cancel
	w.mu.Unlock()
	defer func() {
		cancel()
		w.mu.Lock()
		delete(w.cancels, id)
		w.mu.Unlock()
	}()

	start := time.Now()
	w.log.Info("convirtiendo vídeo", "id", id, "titulo", v.Title)
	if err := w.store.SetVideoProcessing(id); err != nil {
		return
	}
	duration, err := w.convert(ctx, v)
	if err != nil {
		if parent.Err() != nil {
			// El servidor se está apagando: se reanudará al arrancar.
			return
		}
		if ctx.Err() != nil {
			w.log.Info("conversión cancelada", "id", id)
			if _, err := w.store.GetVideo(id); err != nil {
				os.RemoveAll(w.VideoDir(id)) // borrado mientras se convertía
			}
			return
		}
		w.log.Error("error convirtiendo vídeo", "id", id, "err", err)
		os.RemoveAll(w.HLSDir(id) + ".tmp")
		w.store.SetVideoFailed(id, err.Error())
		return
	}
	if err := w.store.SetVideoReady(id, duration); err != nil {
		// El vídeo se borró mientras se convertía.
		os.RemoveAll(w.VideoDir(id))
		return
	}
	w.log.Info("vídeo listo", "id", id, "tiempo", time.Since(start).Round(time.Second).String())
	w.RequestPreview(id)
}

// ---------- conversión ----------

type probeInfo struct {
	Duration float64
	Width    int
	Height   int
	HasAudio bool
}

type variant struct {
	short   int // lado corto en píxeles (1080, 720, 480...)
	bitrate int // kbps
}

var ladder = []variant{{1080, 5000}, {720, 2800}, {480, 1400}}

func (w *Worker) convert(ctx context.Context, v *store.Video) (float64, error) {
	src := w.UploadPath(v.ID)
	if _, err := os.Stat(src); err != nil {
		return 0, errors.New("no se encuentra el archivo subido")
	}
	info, err := probe(ctx, src)
	if err != nil {
		return 0, err
	}

	outDir := w.HLSDir(v.ID) + ".tmp"
	os.RemoveAll(outDir)
	if err := os.MkdirAll(outDir, 0o750); err != nil {
		return 0, err
	}

	// La clave se escribe en un archivo temporal solo mientras FFmpeg la necesita.
	tmpDir, err := os.MkdirTemp(filepath.Join(w.dataDir, "tmp"), "key-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmpDir)
	keyFile := filepath.Join(tmpDir, "key")
	if err := os.WriteFile(keyFile, v.Key, 0o600); err != nil {
		return 0, err
	}
	keyInfo := filepath.Join(tmpDir, "keyinfo")
	iv := store.RandomHex(16)
	if err := os.WriteFile(keyInfo, []byte("/key/"+v.ID+"\n"+keyFile+"\n"+iv+"\n"), 0o600); err != nil {
		return 0, err
	}

	variants := pickVariants(info)
	args := buildArgs(src, outDir, keyInfo, w.preset, info, variants)
	if err := runFFmpeg(ctx, args, info.Duration, func(p int) {
		w.store.SetVideoProgress(v.ID, p)
	}); err != nil {
		return 0, err
	}

	if err := makeThumb(ctx, src, filepath.Join(outDir, "thumb.jpg"), info.Duration); err != nil {
		w.log.Warn("no se pudo crear la miniatura", "id", v.ID, "err", err)
	}

	// Sustituye la versión anterior de forma atómica.
	final := w.HLSDir(v.ID)
	os.RemoveAll(final)
	if err := os.Rename(outDir, final); err != nil {
		return 0, err
	}
	if _, err := os.Stat(filepath.Join(final, "thumb.jpg")); err == nil {
		os.Rename(filepath.Join(final, "thumb.jpg"), w.ThumbPath(v.ID))
	}

	if w.keepOrig {
		if err := os.Rename(src, w.OriginalPath(v.ID, v.SourceName)); err != nil {
			w.log.Warn("no se pudo guardar el original", "id", v.ID, "err", err)
		}
	} else {
		os.Remove(src)
	}
	return info.Duration, nil
}

func pickVariants(info probeInfo) []variant {
	short := info.Height
	if info.Width < short {
		short = info.Width
	}
	var out []variant
	for _, l := range ladder {
		// Pequeño margen para vídeos casi exactos (p. ej. 1072 px cuenta como 1080);
		// nunca se amplía: buildArgs limita la escala al tamaño original.
		if short >= l.short*95/100 {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		// Vídeo muy pequeño: una sola calidad a su tamaño original (par).
		s := short &^ 1
		if s < 2 {
			s = 2
		}
		out = []variant{{s, 900}}
	}
	return out
}

func buildArgs(src, outDir, keyInfo, preset string, info probeInfo, vs []variant) []string {
	portrait := info.Height > info.Width
	n := len(vs)

	var fc strings.Builder
	fc.WriteString(fmt.Sprintf("[0:v:0]split=%d", n))
	for i := range vs {
		fc.WriteString(fmt.Sprintf("[s%d]", i))
	}
	for i, v := range vs {
		short := v.short
		if srcShort := min(info.Width, info.Height) &^ 1; short > srcShort {
			short = srcShort
		}
		scale := fmt.Sprintf("scale=-2:%d", short)
		if portrait {
			scale = fmt.Sprintf("scale=%d:-2", short)
		}
		fc.WriteString(fmt.Sprintf(";[s%d]%s,format=yuv420p[v%d]", i, scale, i))
	}

	args := []string{"-hide_banner", "-nostdin", "-y", "-i", src, "-filter_complex", fc.String()}
	var streamMap []string
	for i, v := range vs {
		args = append(args,
			"-map", fmt.Sprintf("[v%d]", i),
			fmt.Sprintf("-c:v:%d", i), "libx264",
			fmt.Sprintf("-b:v:%d", i), fmt.Sprintf("%dk", v.bitrate),
			fmt.Sprintf("-maxrate:v:%d", i), fmt.Sprintf("%dk", v.bitrate*107/100),
			fmt.Sprintf("-bufsize:v:%d", i), fmt.Sprintf("%dk", v.bitrate*3/2),
		)
		if info.HasAudio {
			streamMap = append(streamMap, fmt.Sprintf("v:%d,a:%d", i, i))
		} else {
			streamMap = append(streamMap, fmt.Sprintf("v:%d", i))
		}
	}
	if info.HasAudio {
		for range vs {
			args = append(args, "-map", "0:a:0")
		}
		args = append(args, "-c:a", "aac", "-b:a", "128k", "-ac", "2")
	}
	args = append(args,
		"-preset", preset,
		"-profile:v", "high",
		"-force_key_frames", "expr:gte(t,n_forced*2)",
		"-sc_threshold", "0",
		"-f", "hls",
		"-hls_time", "6",
		"-hls_playlist_type", "vod",
		"-hls_flags", "independent_segments",
		"-hls_key_info_file", keyInfo,
		"-hls_segment_filename", filepath.Join(outDir, "v%v", "seg_%05d.ts"),
		"-master_pl_name", "master.m3u8",
		"-var_stream_map", strings.Join(streamMap, " "),
		"-progress", "pipe:1", "-nostats",
		filepath.Join(outDir, "v%v", "index.m3u8"),
	)
	return args
}

func runFFmpeg(ctx context.Context, args []string, duration float64, onProgress func(int)) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr := &tailBuffer{max: 4096}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo ejecutar ffmpeg: %w", err)
	}

	last := -1
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		k, val, ok := strings.Cut(sc.Text(), "=")
		if !ok || (k != "out_time_us" && k != "out_time_ms") || duration <= 0 {
			continue
		}
		us, err := strconv.ParseFloat(val, 64)
		if err != nil {
			continue
		}
		p := int(math.Min(99, math.Max(0, us/1e6/duration*100)))
		if p != last {
			last = p
			onProgress(p)
		}
	}
	io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg falló: %s", lastLines(stderr.String(), 3))
	}
	return nil
}

// Miniaturas: siempre 1280×720 (16:9) y nítidas. Si el vídeo no es 16:9 (por
// ejemplo, grabado en vertical con el móvil), se ve entero en el centro sobre
// un fondo desenfocado del propio vídeo, como en las webs de vídeos.
const (
	ThumbW = 1280
	ThumbH = 720
)

var thumbFilter = fmt.Sprintf("split[a][b];"+
	"[a]scale=%[1]d:%[2]d:force_original_aspect_ratio=increase,crop=%[1]d:%[2]d,boxblur=24:2,eq=brightness=-0.12[bg];"+
	"[b]scale=%[1]d:%[2]d:force_original_aspect_ratio=decrease[fg];"+
	"[bg][fg]overlay=(W-w)/2:(H-h)/2,setsar=1", ThumbW, ThumbH)

func makeThumb(ctx context.Context, src, dst string, duration float64, extra ...string) error {
	at := duration * 0.1
	if at > 30 {
		at = 30
	}
	return makeThumbAt(ctx, src, dst, at, extra...)
}

// makeThumbAt hace la miniatura con el fotograma del segundo at.
func makeThumbAt(ctx context.Context, src, dst string, at float64, extra ...string) error {
	args := append([]string{"-hide_banner", "-nostdin", "-y"}, extra...)
	args = append(args, "-ss", strconv.FormatFloat(at, 'f', 2, 64), "-i", src,
		"-frames:v", "1", "-filter_complex", thumbFilter, "-q:v", "3", dst)
	out, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, lastLines(string(out), 2))
	}
	return nil
}

func probe(ctx context.Context, src string) (probeInfo, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", src).Output()
	if err != nil {
		return probeInfo{}, errors.New("el archivo no es un vídeo válido")
	}
	var p struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType   string            `json:"codec_type"`
			Width       int               `json:"width"`
			Height      int               `json:"height"`
			Tags        map[string]string `json:"tags"`
			Disposition map[string]int    `json:"disposition"`
			SideData    []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return probeInfo{}, errors.New("no se pudo leer la información del vídeo")
	}
	var info probeInfo
	info.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	foundVideo := false
	for _, s := range p.Streams {
		switch s.CodecType {
		case "video":
			if foundVideo || s.Disposition["attached_pic"] == 1 {
				continue
			}
			foundVideo = true
			info.Width, info.Height = s.Width, s.Height
			rot := 0.0
			if r, err := strconv.ParseFloat(s.Tags["rotate"], 64); err == nil {
				rot = r
			}
			for _, sd := range s.SideData {
				if sd.Rotation != 0 {
					rot = sd.Rotation
				}
			}
			if int(math.Abs(rot))%180 == 90 {
				info.Width, info.Height = info.Height, info.Width
			}
		case "audio":
			info.HasAudio = true
		}
	}
	if !foundVideo || info.Width == 0 || info.Height == 0 {
		return info, errors.New("el archivo no contiene vídeo")
	}
	if info.Duration <= 0 {
		return info, errors.New("no se pudo determinar la duración del vídeo")
	}
	return info, nil
}

// ---------- utilidades ----------

type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// KeyHex se usa en los tests para descifrar segmentos.
func KeyHex(k []byte) string { return hex.EncodeToString(k) }
