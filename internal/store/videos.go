package store

import (
	"crypto/rand"
	"database/sql"
	"errors"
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
}

func (v *Video) Ready() bool { return v.Status == StatusReady }

const videoCols = `id, title, description, status, progress, duration, error, enc_key, source_name, created_at`

func scanVideo(row interface{ Scan(...any) error }) (*Video, error) {
	var v Video
	var created int64
	err := row.Scan(&v.ID, &v.Title, &v.Description, &v.Status, &v.Progress, &v.Duration, &v.Error, &v.Key, &v.SourceName, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.CreatedAt = fromUnix(created)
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

func (s *Store) GetVideo(id string) (*Video, error) {
	return scanVideo(s.db.QueryRow(`SELECT `+videoCols+` FROM videos WHERE id = ?`, id))
}

// ListVideos devuelve los vídeos. Con readyOnly solo los publicados.
func (s *Store) ListVideos(readyOnly, oldestFirst bool) ([]*Video, error) {
	q := `SELECT ` + videoCols + ` FROM videos`
	var args []any
	if readyOnly {
		q += ` WHERE status = ?`
		args = append(args, StatusReady)
	}
	if oldestFirst {
		q += ` ORDER BY created_at ASC, id ASC`
	} else {
		q += ` ORDER BY created_at DESC, id DESC`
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
