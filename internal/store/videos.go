package store

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const (
	StatusQueued     = "queued"
	StatusProcessing = "processing"
	StatusReady      = "ready"
	StatusFailed     = "failed"
)

type Video struct {
	ID          string
	Title       string
	Description string
	Status      string
	Progress    int
	Duration    float64 // segundos
	Error       string
	Key         []byte // clave AES-128 del HLS
	SourceName  string // nombre del archivo subido
	CreatedAt   time.Time

	// Venta.
	Access     string // AccessSub, AccessBuy o AccessBoth
	PriceCents int    // precio de compra suelta, en céntimos

	// Vista previa (clip corto sin cifrar que ve quien no tiene acceso).
	PreviewStart float64 // segundo de inicio; -1 = automático
	PreviewLen   float64 // duración en segundos; 0 = sin vista previa
	PreviewReady bool

	Tags []string // etiquetas, en minúsculas

	Kind   string // KindVideo o KindPhotos
	Photos int    // número de fotos (galerías)

	// Publicación programada: hasta PublishAt solo lo ve el administrador.
	PublishAt  time.Time // cero = al estar listo
	UploadedAt time.Time // cuándo se subió (CreatedAt es cuándo se publica)
}

// Published indica si ya se puede ver en la web.
func (v *Video) Published(now time.Time) bool {
	return v.Ready() && (v.PublishAt.IsZero() || !v.PublishAt.After(now))
}

// Tipos de contenido.
const (
	KindVideo  = ""
	KindPhotos = "photos" // galería de fotos
)

// IsAlbum indica si es una galería de fotos en vez de un vídeo.
func (v *Video) IsAlbum() bool { return v.Kind == KindPhotos }

// Modos de acceso a un vídeo.
const (
	AccessSub  = "sub"  // incluido en la suscripción
	AccessBuy  = "buy"  // solo se puede comprar suelto
	AccessBoth = "both" // incluido en la suscripción y también a la venta suelto
)

func ValidAccess(a string) bool { return a == AccessSub || a == AccessBuy || a == AccessBoth }

func (v *Video) Ready() bool { return v.Status == StatusReady }

// InSubscription indica si el vídeo entra en la suscripción.
func (v *Video) InSubscription() bool { return v.Access != AccessBuy }

// ForSale indica si el vídeo se puede comprar suelto.
func (v *Video) ForSale() bool { return v.Access == AccessBuy || v.Access == AccessBoth }

// PreviewAt devuelve el inicio y la duración de la vista previa para la
// duración del vídeo (el inicio automático es al 15 % del vídeo).
func (v *Video) PreviewAt() (start, length float64) {
	length = v.PreviewLen
	if length <= 0 || v.Duration <= 0 {
		return 0, 0
	}
	if length > v.Duration {
		length = v.Duration
	}
	start = v.PreviewStart
	if start < 0 {
		start = v.Duration * 0.15
	}
	if start+length > v.Duration {
		start = v.Duration - length
	}
	if start < 0 {
		start = 0
	}
	return start, length
}

const videoCols = `id, title, description, status, progress, duration, error, enc_key, source_name, created_at, access, price_cents, preview_start, preview_len, preview_ready, tags, kind, publish_at,
	(SELECT COUNT(*) FROM photos WHERE photos.album_id = videos.id)`

func scanVideo(row interface{ Scan(...any) error }) (*Video, error) {
	var v Video
	var created int64
	var pready int
	var tags string
	var publishAt int64
	err := row.Scan(&v.ID, &v.Title, &v.Description, &v.Status, &v.Progress, &v.Duration, &v.Error, &v.Key, &v.SourceName, &created,
		&v.Access, &v.PriceCents, &v.PreviewStart, &v.PreviewLen, &pready, &tags, &v.Kind, &publishAt, &v.Photos)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.CreatedAt = fromUnix(created)
	v.UploadedAt = v.CreatedAt
	if publishAt > 0 {
		v.PublishAt = fromUnix(publishAt)
		if publishAt > created {
			v.CreatedAt = v.PublishAt // en la web sale con la fecha de publicación
		}
	}
	v.PreviewReady = pready == 1
	if tags != "" {
		v.Tags = strings.Split(tags, ",")
	}
	return &v, nil
}

// CreateVideo registra un vídeo pendiente de convertir con una clave de cifrado nueva.
func (s *Store) CreateVideo(id, title, description, sourceName string) (*Video, error) {
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	_, err := s.db.Exec(`INSERT INTO videos (id, title, description, status, enc_key, source_name, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, title, description, StatusQueued, key, sourceName, unix(s.now()))
	if err != nil {
		return nil, err
	}
	return s.GetVideo(id)
}

// CreateAlbum registra una galería de fotos, publicada y sin vista previa.
func (s *Store) CreateAlbum(id, title, description string) (*Video, error) {
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	_, err := s.db.Exec(`INSERT INTO videos (id, title, description, status, enc_key, created_at, kind, preview_len) VALUES (?, ?, ?, ?, ?, ?, ?, 0)`,
		id, title, description, StatusReady, key, unix(s.now()), KindPhotos)
	if err != nil {
		return nil, err
	}
	return s.GetVideo(id)
}

func (s *Store) GetVideo(id string) (*Video, error) {
	return scanVideo(s.db.QueryRow(`SELECT `+videoCols+` FROM videos WHERE id = ?`, id))
}

// ListVideos devuelve los vídeos. Con readyOnly solo los publicados.
func (s *Store) ListVideos(readyOnly, oldestFirst bool) ([]*Video, error) {
	q := `SELECT ` + videoCols + ` FROM videos`
	var args []any
	if readyOnly {
		// Las galerías sin fotos y lo programado para más adelante no se publican.
		q += ` WHERE status = ? AND (kind <> 'photos' OR EXISTS (SELECT 1 FROM photos WHERE photos.album_id = videos.id))
			AND publish_at <= ?`
		args = append(args, StatusReady, unix(s.now()))
	}
	if oldestFirst {
		q += ` ORDER BY MAX(created_at, publish_at) ASC, id ASC`
	} else {
		q += ` ORDER BY MAX(created_at, publish_at) DESC, id DESC`
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Video
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VideosToNotify: lo publicado (listo, con fotos si es galería y ya en su fecha)
// que todavía no se ha anunciado con una notificación. Espera grace desde la
// subida, para que dé tiempo a ponerle título o programarlo.
func (s *Store) VideosToNotify(grace time.Duration) ([]*Video, error) {
	rows, err := s.db.Query(`SELECT `+videoCols+` FROM videos WHERE notified = 0 AND status = ?
		AND (kind <> 'photos' OR EXISTS (SELECT 1 FROM photos WHERE photos.album_id = videos.id))
		AND publish_at <= ? AND created_at <= ? ORDER BY MAX(created_at, publish_at) ASC`,
		StatusReady, unix(s.now()), unix(s.now().Add(-grace)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Video
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// MarkNotified apunta que el vídeo ya se ha anunciado.
func (s *Store) MarkNotified(id string) error {
	_, err := s.db.Exec(`UPDATE videos SET notified = 1 WHERE id = ?`, id)
	return err
}

// PendingVideos devuelve los vídeos en cola o a medias (p. ej. tras un reinicio).
func (s *Store) PendingVideos() ([]*Video, error) {
	rows, err := s.db.Query(`SELECT `+videoCols+` FROM videos WHERE status IN (?, ?) ORDER BY created_at ASC`, StatusQueued, StatusProcessing)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Video
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) SetVideoProcessing(id string) error {
	return s.execOne(`UPDATE videos SET status = ?, progress = 0, error = '' WHERE id = ?`, StatusProcessing, id)
}

func (s *Store) SetVideoProgress(id string, progress int) error {
	_, err := s.db.Exec(`UPDATE videos SET progress = ? WHERE id = ? AND status = ?`, progress, id, StatusProcessing)
	return err
}

func (s *Store) SetVideoReady(id string, duration float64) error {
	return s.execOne(`UPDATE videos SET status = ?, progress = 100, duration = ?, error = '' WHERE id = ?`, StatusReady, duration, id)
}

func (s *Store) SetVideoFailed(id, msg string) error {
	if len(msg) > 500 {
		msg = msg[len(msg)-500:]
	}
	return s.execOne(`UPDATE videos SET status = ?, error = ? WHERE id = ?`, StatusFailed, msg, id)
}

func (s *Store) UpdateVideoMeta(id, title, description string) error {
	return s.execOne(`UPDATE videos SET title = ?, description = ? WHERE id = ?`, title, description, id)
}

func (s *Store) DeleteVideo(id string) error {
	return s.execOne(`DELETE FROM videos WHERE id = ?`, id)
}

// SetPublishAt programa la publicación (cero = ya).
func (s *Store) SetPublishAt(id string, at time.Time) error {
	var n int64
	if !at.IsZero() {
		n = unix(at)
	}
	return s.execOne(`UPDATE videos SET publish_at = ? WHERE id = ?`, n, id)
}

// SetVideoTags guarda las etiquetas del vídeo (ya normalizadas).
func (s *Store) SetVideoTags(id string, tags []string) error {
	return s.execOne(`UPDATE videos SET tags = ? WHERE id = ?`, strings.Join(tags, ","), id)
}

// UpdateVideoSale cambia cómo se accede al vídeo y su precio.
func (s *Store) UpdateVideoSale(id, access string, priceCents int) error {
	return s.execOne(`UPDATE videos SET access = ?, price_cents = ? WHERE id = ?`, access, priceCents, id)
}

// SetPreview guarda el inicio (-1 = automático) y la duración (0 = sin vista
// previa) del clip; queda pendiente de generar.
func (s *Store) SetPreview(id string, start, length float64) error {
	return s.execOne(`UPDATE videos SET preview_start = ?, preview_len = ?, preview_ready = 0 WHERE id = ?`, start, length, id)
}

func (s *Store) SetPreviewReady(id string, ready bool) error {
	r := 0
	if ready {
		r = 1
	}
	return s.execOne(`UPDATE videos SET preview_ready = ? WHERE id = ?`, r, id)
}
