package server

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"plataforma/internal/store"
)

// Mantenimiento: copias automáticas de la base de datos y uso del disco.

const keepBackups = 14

var backupNameRe = regexp.MustCompile(`^plataforma-\d{4}-\d{2}-\d{2}(-\d{6})?\.db$`)

func (s *Server) backupDir() string { return filepath.Join(s.cfg.DataDir, "copias") }

type backupFile struct {
	Name string
	Size int64
	At   time.Time
}

// listBackups devuelve las copias guardadas, la más reciente primero.
func (s *Server) listBackups() []backupFile {
	entries, _ := os.ReadDir(s.backupDir())
	var out []backupFile
	for _, e := range entries {
		if !backupNameRe.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, backupFile{Name: e.Name(), Size: info.Size(), At: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// makeBackup guarda una copia; si manual, con la hora para no pisar la del día.
func (s *Server) makeBackup(manual bool) (string, error) {
	if err := os.MkdirAll(s.backupDir(), 0o750); err != nil {
		return "", err
	}
	now := s.store.Now().In(s.cfg.Location)
	name := "plataforma-" + now.Format("2006-01-02") + ".db"
	if manual {
		name = "plataforma-" + now.Format("2006-01-02-150405") + ".db"
	}
	dest := filepath.Join(s.backupDir(), name)
	tmp := dest + ".tmp"
	os.Remove(tmp)
	if err := s.store.Backup(tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	s.pruneBackups()
	return name, nil
}

func (s *Server) pruneBackups() {
	list := s.listBackups()
	for i := keepBackups; i < len(list); i++ {
		os.Remove(filepath.Join(s.backupDir(), list[i].Name))
	}
}

// autoBackup hace la copia del día si aún no existe.
func (s *Server) autoBackup() {
	today := "plataforma-" + s.store.Now().In(s.cfg.Location).Format("2006-01-02")
	for _, b := range s.listBackups() {
		if strings.HasPrefix(b.Name, today) {
			return
		}
	}
	if name, err := s.makeBackup(false); err != nil {
		s.log.Error("copia automática", "err", err)
	} else {
		s.log.Info("copia automática guardada", "archivo", name)
	}
}

func (s *Server) handleMakeBackup(w http.ResponseWriter, r *http.Request) {
	if _, err := s.makeBackup(true); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "copia", "Copia de seguridad hecha a mano")
	redirect(w, r, "/admin/ajustes?ok=copia#copias")
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !backupNameRe.MatchString(name) {
		s.notFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.backupDir(), name))
	if err != nil {
		s.notFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		s.notFound(w, r)
		return
	}
	s.audit(r, "copia", "Descargó la copia "+name)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// ---------- uso del disco ----------

type diskUsage struct {
	Free, Total  uint64
	Known        bool
	Low          bool // queda poco: avisar en el panel
	Videos       int64
	Originals    int64
	Consents     int64
	Backups      int64
	PerVideo     map[string]int64
	HasOriginal  map[string]bool
	OriginalSize map[string]int64
}

func (d diskUsage) UsedPct() int {
	if d.Total == 0 {
		return 0
	}
	return int(100 - d.Free*100/d.Total)
}

var usageCache struct {
	sync.Mutex
	at time.Time
	u  diskUsage
}

func dirSize(path string) int64 {
	var n int64
	filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// lowDisk indica si queda poco espacio: menos de 5 GB o del 10 %.
func lowDisk(free, total uint64) bool {
	return total > 0 && (free < 5<<30 || free*10 < total)
}

// diskUsage mide el espacio (se guarda 5 minutos: recorrer los vídeos cuesta).
func (s *Server) diskUsage(videos []*store.Video, fresh bool) diskUsage {
	usageCache.Lock()
	defer usageCache.Unlock()
	if !fresh && time.Since(usageCache.at) < 5*time.Minute && usageCache.u.PerVideo != nil {
		return usageCache.u
	}
	u := diskUsage{PerVideo: map[string]int64{}, HasOriginal: map[string]bool{}, OriginalSize: map[string]int64{}}
	u.Free, u.Total, u.Known = diskSpace(s.cfg.DataDir)
	u.Low = u.Known && lowDisk(u.Free, u.Total)
	for _, v := range videos {
		n := dirSize(s.worker.VideoDir(v.ID))
		u.PerVideo[v.ID] = n
		u.Videos += n
		if v.SourceName != "" {
			if info, err := os.Stat(s.worker.OriginalPath(v.ID, v.SourceName)); err == nil {
				u.HasOriginal[v.ID] = true
				u.OriginalSize[v.ID] = info.Size()
			}
		}
	}
	u.Originals = dirSize(filepath.Join(s.cfg.DataDir, "originals"))
	u.Consents = dirSize(s.consentDir())
	u.Backups = dirSize(s.backupDir())
	usageCache.at, usageCache.u = time.Now(), u
	return u
}

func forgetUsage() {
	usageCache.Lock()
	usageCache.at = time.Time{}
	usageCache.Unlock()
}

// handleDeleteOriginal borra el archivo original de un vídeo ya convertido.
func (s *Server) handleDeleteOriginal(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	if !v.Ready() || v.SourceName == "" {
		redirect(w, r, "/admin/ajustes#almacenamiento")
		return
	}
	if err := os.Remove(s.worker.OriginalPath(v.ID, v.SourceName)); err != nil && !os.IsNotExist(err) {
		s.serverError(w, r, err)
		return
	}
	forgetUsage()
	s.audit(r, "video", "Borró el original de «"+v.Title+"»")
	redirect(w, r, "/admin/ajustes?ok=original#almacenamiento")
}

// handleDeleteAllOriginals borra los originales de todos los vídeos convertidos.
func (s *Server) handleDeleteAllOriginals(w http.ResponseWriter, r *http.Request) {
	videos, err := s.store.ListVideos(true, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	n := 0
	for _, v := range videos {
		if v.SourceName != "" && os.Remove(s.worker.OriginalPath(v.ID, v.SourceName)) == nil {
			n++
		}
	}
	forgetUsage()
	s.audit(r, "video", fmt.Sprintf("Borró %d originales", n))
	redirect(w, r, "/admin/ajustes?ok=originales#almacenamiento")
}

// tamano escribe un tamaño en bytes de forma legible («1,4 GB»).
func tamano(n any) string {
	var b float64
	switch v := n.(type) {
	case int64:
		b = float64(v)
	case uint64:
		b = float64(v)
	case int:
		b = float64(v)
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for b >= 1024 && i < len(units)-1 {
		b /= 1024
		i++
	}
	if i <= 1 {
		return fmt.Sprintf("%.0f %s", b, units[i])
	}
	return strings.Replace(fmt.Sprintf("%.1f %s", b, units[i]), ".", ",", 1)
}
