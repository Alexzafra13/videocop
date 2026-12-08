package store

import "time"

// Photo es una foto de una galería.
type Photo struct {
	ID        int64
	AlbumID   string
	Pos       int
	Width     int
	Height    int
	CreatedAt time.Time
}

// AddPhoto añade una foto al final de la galería.
func (s *Store) AddPhoto(albumID string, width, height int) (*Photo, error) {
	now := s.now()
	res, err := s.db.Exec(`INSERT INTO photos (album_id, pos, width, height, created_at)
		VALUES (?, (SELECT COALESCE(MAX(pos), 0) + 1 FROM photos WHERE album_id = ?), ?, ?, ?)`,
		albumID, albumID, width, height, unix(now))
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetPhoto(id)
}

func (s *Store) GetPhoto(id int64) (*Photo, error) {
	var p Photo
	var created int64
	err := s.db.QueryRow(`SELECT id, album_id, pos, width, height, created_at FROM photos WHERE id = ?`, id).
		Scan(&p.ID, &p.AlbumID, &p.Pos, &p.Width, &p.Height, &created)
	if err != nil {
		return nil, ErrNotFound
	}
	p.CreatedAt = fromUnix(created)
	return &p, nil
}

// Photos devuelve las fotos de una galería en orden.
func (s *Store) Photos(albumID string) ([]Photo, error) {
	rows, err := s.db.Query(`SELECT id, album_id, pos, width, height, created_at FROM photos WHERE album_id = ? ORDER BY pos, id`, albumID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Photo
	for rows.Next() {
		var p Photo
		var created int64
		if err := rows.Scan(&p.ID, &p.AlbumID, &p.Pos, &p.Width, &p.Height, &created); err != nil {
			return nil, err
		}
		p.CreatedAt = fromUnix(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) DeletePhoto(id int64) error {
	return s.execOne(`DELETE FROM photos WHERE id = ?`, id)
}

// MovePhotoFirst pone una foto la primera (la portada).
func (s *Store) MovePhotoFirst(albumID string, id int64) error {
	return s.execOne(`UPDATE photos SET pos = (SELECT COALESCE(MIN(pos), 0) - 1 FROM photos WHERE album_id = ?) WHERE id = ? AND album_id = ?`, albumID, id, albumID)
}

func (s *Store) SetPhotoSize(id int64, width, height int) error {
	return s.execOne(`UPDATE photos SET width = ?, height = ? WHERE id = ?`, width, height, id)
}
