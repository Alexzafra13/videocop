package store

import "time"

// Progreso de reproducción («Seguir viendo») y favoritos de cada cuenta.

// SetProgress guarda por dónde va una cuenta en un vídeo; pos <= 0 lo borra (terminado).
func (s *Store) SetProgress(userID int64, videoID string, pos float64) error {
	if pos <= 0 {
		_, err := s.db.Exec(`DELETE FROM progress WHERE user_id = ? AND video_id = ?`, userID, videoID)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO progress (user_id, video_id, pos, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, video_id) DO UPDATE SET pos = excluded.pos, updated_at = excluded.updated_at`,
		userID, videoID, pos, unix(s.now()))
	return err
}

// Progress devuelve la posición guardada de cada vídeo empezado y cuándo se vio.
func (s *Store) Progress(userID int64) (map[string]float64, map[string]time.Time, error) {
	rows, err := s.db.Query(`SELECT video_id, pos, updated_at FROM progress WHERE user_id = ?`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	pos, at := map[string]float64{}, map[string]time.Time{}
	for rows.Next() {
		var id string
		var p float64
		var u int64
		if err := rows.Scan(&id, &p, &u); err != nil {
			return nil, nil, err
		}
		pos[id], at[id] = p, fromUnix(u)
	}
	return pos, at, rows.Err()
}

// ToggleFavorite marca o desmarca un favorito y devuelve si queda marcado.
func (s *Store) ToggleFavorite(userID int64, videoID string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM favorites WHERE user_id = ? AND video_id = ?`, userID, videoID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return false, nil
	}
	_, err = s.db.Exec(`INSERT INTO favorites (user_id, video_id, created_at) VALUES (?, ?, ?)`, userID, videoID, unix(s.now()))
	return err == nil, err
}

// Favorites devuelve los favoritos de una cuenta.
func (s *Store) Favorites(userID int64) (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT video_id FROM favorites WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) IsFavorite(userID int64, videoID string) bool {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM favorites WHERE user_id = ? AND video_id = ?`, userID, videoID).Scan(&n)
	return n > 0
}
