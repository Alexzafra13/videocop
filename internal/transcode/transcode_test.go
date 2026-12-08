package transcode

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"plataforma/internal/store"
)

func TestPickVariants(t *testing.T) {
	cases := []struct {
		w, h int
		want []int
	}{
		{1920, 1080, []int{1080, 720, 480}},
		{1080, 1920, []int{1080, 720, 480}}, // vertical
		{3840, 2160, []int{1080, 720, 480}},
		{1280, 720, []int{720, 480}},
		{1920, 1072, []int{1080, 720, 480}},
		{640, 360, []int{360}}, // pequeño: una sola calidad a su tamaño original
		{853, 481, []int{480}},
	}
	for _, c := range cases {
		got := pickVariants(probeInfo{Width: c.w, Height: c.h})
		var shorts []int
		for _, v := range got {
			shorts = append(shorts, v.short)
		}
		if len(shorts) != len(c.want) {
			t.Errorf("%dx%d: %v, se esperaba %v", c.w, c.h, shorts, c.want)
			continue
		}
		for i := range shorts {
			if shorts[i] != c.want[i] {
				t.Errorf("%dx%d: %v, se esperaba %v", c.w, c.h, shorts, c.want)
			}
		}
	}
}

func TestConvertEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg no está instalado")
	}
	dir := t.TempDir()
	if err := PrepareDirs(dir); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w := New(st, dir, "ultrafast", true, slog.New(slog.NewTextHandler(io.Discard, nil)))

	gen := func(id string, args ...string) {
		t.Helper()
		out := w.UploadPath(id)
		full := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)
		full = append(full, "-f", "mp4", out)
		if b, err := exec.Command("ffmpeg", full...).CombinedOutput(); err != nil {
			t.Fatalf("generando vídeo de prueba: %v %s", err, b)
		}
	}
	// Horizontal 720p con audio, vertical sin audio y un archivo que no es vídeo.
	gen("aaaaaaaaaaaaaaaa", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30:duration=8",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=8", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest")
	gen("bbbbbbbbbbbbbbbb", "-f", "lavfi", "-i", "testsrc2=size=720x1280:rate=30:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast")
	os.WriteFile(w.UploadPath("cccccccccccccccc"), []byte("esto no es un vídeo"), 0o644)

	for _, id := range []string{"aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb", "cccccccccccccccc"} {
		if _, err := st.CreateVideo(id, id, "", id+".mp4"); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.Start(ctx)

	deadline := time.Now().Add(3 * time.Minute)
	for {
		pending, _ := st.PendingVideos()
		if len(pending) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("la conversión tarda demasiado")
		}
		time.Sleep(300 * time.Millisecond)
	}

	// Las vistas previas se generan solas tras convertir.
	for _, id := range []string{"aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"} {
		for {
			if v, _ := st.GetVideo(id); v.PreviewReady {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("falta la vista previa de %s", id)
			}
			time.Sleep(200 * time.Millisecond)
		}
		if d := probeDuration(t, w.PreviewPath(id)); d < 3.5 {
			t.Fatalf("vista previa de %s demasiado corta: %v", id, d)
		}
	}
	// Miniaturas en HD y 16:9, también si el vídeo no lo es.
	for _, id := range []string{"aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"} {
		if !w.thumbUpToDate(id) {
			t.Fatalf("la miniatura de %s debería ser de %dx%d", id, ThumbW, ThumbH)
		}
	}
	// Una miniatura antigua se rehace a partir del HLS cifrado.
	os.WriteFile(w.ThumbPath("aaaaaaaaaaaaaaaa"), []byte("vieja"), 0o644)
	w.RequestThumb("aaaaaaaaaaaaaaaa")
	for !w.thumbUpToDate("aaaaaaaaaaaaaaaa") {
		if time.Now().After(deadline) {
			t.Fatal("no se rehízo la miniatura")
		}
		time.Sleep(200 * time.Millisecond)
	}
	// Vista previa elegida a mano: 2 s desde el segundo 5.
	st.SetPreview("aaaaaaaaaaaaaaaa", 5, 2)
	if err := w.makePreview(ctx, "aaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	if d := probeDuration(t, w.PreviewPath("aaaaaaaaaaaaaaaa")); d < 1.8 || d > 2.4 {
		t.Fatalf("vista previa a mano: %v s", d)
	}
	// Sin vista previa: se borra.
	st.SetPreview("bbbbbbbbbbbbbbbb", -1, 0)
	w.makePreview(ctx, "bbbbbbbbbbbbbbbb")
	if _, err := os.Stat(w.PreviewPath("bbbbbbbbbbbbbbbb")); !os.IsNotExist(err) {
		t.Fatal("la vista previa desactivada debería borrarse")
	}

	// --- horizontal con audio ---
	v, _ := st.GetVideo("aaaaaaaaaaaaaaaa")
	if v.Status != store.StatusReady {
		t.Fatalf("vídeo horizontal: estado %s, error %q", v.Status, v.Error)
	}
	if v.Duration < 7.5 || v.Duration > 8.5 {
		t.Fatalf("duración = %v", v.Duration)
	}
	hls := w.HLSDir(v.ID)
	master := readFile(t, filepath.Join(hls, "master.m3u8"))
	if strings.Count(master, "#EXT-X-STREAM-INF") != 2 || !strings.Contains(master, "RESOLUTION=1280x720") || !strings.Contains(master, "RESOLUTION=854x480") {
		t.Fatalf("lista maestra inesperada:\n%s", master)
	}
	if !strings.Contains(master, "mp4a") {
		t.Fatalf("debería incluir audio:\n%s", master)
	}
	checkEncrypted(t, hls, v)
	if _, err := os.Stat(w.ThumbPath(v.ID)); err != nil {
		t.Fatal("falta la miniatura")
	}
	if _, err := os.Stat(w.UploadPath(v.ID)); !os.IsNotExist(err) {
		t.Fatal("el archivo subido debería haberse movido a originals")
	}
	if _, err := os.Stat(filepath.Join(dir, "originals", v.ID+".mp4")); err != nil {
		t.Fatal("debería guardarse el original")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "tmp", "*")); len(left) != 0 {
		t.Fatalf("la clave temporal no se borró: %v", left)
	}

	// --- vertical sin audio ---
	v2, _ := st.GetVideo("bbbbbbbbbbbbbbbb")
	if v2.Status != store.StatusReady {
		t.Fatalf("vídeo vertical: estado %s, error %q", v2.Status, v2.Error)
	}
	m2 := readFile(t, filepath.Join(w.HLSDir(v2.ID), "master.m3u8"))
	if !strings.Contains(m2, "RESOLUTION=720x1280") || !strings.Contains(m2, "RESOLUTION=480x854") {
		t.Fatalf("lista maestra vertical inesperada:\n%s", m2)
	}
	checkEncrypted(t, w.HLSDir(v2.ID), v2)

	// --- archivo no válido ---
	v3, _ := st.GetVideo("cccccccccccccccc")
	if v3.Status != store.StatusFailed || v3.Error == "" {
		t.Fatalf("archivo no válido: estado %s, error %q", v3.Status, v3.Error)
	}
}

var keyLineRe = regexp.MustCompile(`#EXT-X-KEY:METHOD=AES-128,URI="([^"]+)",IV=0x([0-9a-fA-F]{32})`)

// checkEncrypted comprueba que los segmentos están cifrados y que se descifran con la clave guardada.
func checkEncrypted(t *testing.T, hls string, v *store.Video) {
	t.Helper()
	pl := readFile(t, filepath.Join(hls, "v0", "index.m3u8"))
	m := keyLineRe.FindStringSubmatch(pl)
	if m == nil {
		t.Fatalf("la lista no indica cifrado AES-128:\n%s", pl)
	}
	if m[1] != "/key/"+v.ID {
		t.Fatalf("URI de la clave = %s", m[1])
	}
	seg, err := os.ReadFile(filepath.Join(hls, "v0", "seg_00000.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if len(seg) == 0 || len(seg)%16 != 0 {
		t.Fatalf("tamaño de segmento no cifrado: %d", len(seg))
	}
	if seg[0] == 0x47 && len(seg) > 188 && seg[188] == 0x47 {
		t.Fatal("el segmento parece estar sin cifrar")
	}
	iv, _ := hex.DecodeString(m[2])
	block, _ := aes.NewCipher(v.Key)
	plain := make([]byte, len(seg))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, seg)
	if plain[0] != 0x47 || plain[188] != 0x47 {
		t.Fatal("el segmento no se descifra correctamente con la clave guardada")
	}
	if strings.Contains(pl, "key") && strings.Contains(pl, filepath.Join("tmp")) {
		t.Fatal("la lista no debe revelar rutas internas")
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func probeDuration(t *testing.T, path string) float64 {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	var d float64
	fmt.Sscanf(strings.TrimSpace(string(out)), "%g", &d)
	return d
}
