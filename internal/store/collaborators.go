package store

import (
	"strings"
	"time"
)

// Colaboradores: cuentas que participan en algunos vídeos. Ven esos vídeos
// completos y, en su panel, cuántas veces se han comprado y cuántos
// suscriptores hay. Cada colaboración lleva el porcentaje de las ventas que le
// corresponde (share, de 0 a 100).

// Collab es la participación de un colaborador en un vídeo.
type Collab struct {
	UserID   int64
	Username string
	Share    int // porcentaje de las ventas sueltas
}

// SetVideoCollaborators sustituye los colaboradores de un vídeo (usuario → porcentaje).
// Solo se guardan cuentas que sean de colaborador.
func (s *Store) SetVideoCollaborators(videoID string, shares map[int64]int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM video_collaborators WHERE video_id = ?`, videoID); err != nil {
		return err
	}
	for uid, share := range shares {
		if share < 0 {
			share = 0
		}
		if share > 100 {
			share = 100
		}
		if _, err := tx.Exec(`INSERT INTO video_collaborators (video_id, user_id, share)
			SELECT ?, id, ? FROM users WHERE id = ? AND is_admin = 0 AND role = ?`, videoID, share, uid, RoleCollaborator); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// VideoCollaborators devuelve los colaboradores de cada vídeo (para el panel).
func (s *Store) VideoCollaborators() (map[string][]Collab, error) {
	rows, err := s.db.Query(`SELECT vc.video_id, u.id, u.username, vc.share FROM video_collaborators vc
		JOIN users u ON u.id = vc.user_id ORDER BY u.username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string][]Collab{}
	for rows.Next() {
		var vid string
		var c Collab
		if err := rows.Scan(&vid, &c.UserID, &c.Username, &c.Share); err != nil {
			return nil, err
		}
		m[vid] = append(m[vid], c)
	}
	return m, rows.Err()
}

// CollabShares devuelve los vídeos en los que participa la cuenta y su porcentaje.
func (s *Store) CollabShares(userID int64) (map[string]int, error) {
	rows, err := s.db.Query(`SELECT video_id, share FROM video_collaborators WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]int{}
	for rows.Next() {
		var id string
		var share int
		if err := rows.Scan(&id, &share); err != nil {
			return nil, err
		}
		m[id] = share
	}
	return m, rows.Err()
}

// IsCollaborator indica si la cuenta participa en el vídeo.
func (s *Store) IsCollaborator(userID int64, videoID string) bool {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM video_collaborators WHERE user_id = ? AND video_id = ?`, userID, videoID).Scan(&n)
	return n > 0
}

// Sale es una compra suelta de un vídeo.
type Sale struct {
	VideoID    string
	Title      string // solo en AllSales
	Username   string
	PriceCents int
	CreatedAt  time.Time
}

// SalesOf devuelve las compras de los vídeos indicados, las más recientes primero.
// Las compras anteriores a guardar el precio usan el precio actual del vídeo.
func (s *Store) SalesOf(videoIDs []string) ([]Sale, error) {
	if len(videoIDs) == 0 {
		return nil, nil
	}
	args := make([]any, len(videoIDs))
	for i, id := range videoIDs {
		args[i] = id
	}
	q := `SELECT p.video_id, v.title, u.username, CASE WHEN p.price_cents > 0 THEN p.price_cents ELSE v.price_cents END, p.created_at
		FROM purchases p JOIN users u ON u.id = p.user_id JOIN videos v ON v.id = p.video_id
		WHERE p.video_id IN (?` + strings.Repeat(`, ?`, len(videoIDs)-1) + `)
		ORDER BY p.created_at DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sale
	for rows.Next() {
		var sl Sale
		var created int64
		if err := rows.Scan(&sl.VideoID, &sl.Title, &sl.Username, &sl.PriceCents, &created); err != nil {
			return nil, err
		}
		sl.CreatedAt = fromUnix(created)
		out = append(out, sl)
	}
	return out, rows.Err()
}

// SetCollaboratorVideos fija en qué vídeos participa un colaborador. Los que ya
// tenía conservan su porcentaje; los nuevos reciben share.
func (s *Store) SetCollaboratorVideos(userID int64, videoIDs []string, share int) error {
	if share < 0 {
		share = 0
	}
	if share > 100 {
		share = 100
	}
	u, err := s.GetUser(userID)
	if err != nil {
		return err
	}
	if !u.IsCollab() {
		return ErrNotFound
	}
	keep := map[string]bool{}
	for _, id := range videoIDs {
		keep[id] = true
	}
	current, err := s.CollabShares(userID)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id := range current {
		if !keep[id] {
			if _, err := tx.Exec(`DELETE FROM video_collaborators WHERE user_id = ? AND video_id = ?`, userID, id); err != nil {
				return err
			}
		}
	}
	for id := range keep {
		if _, ok := current[id]; ok {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO video_collaborators (video_id, user_id, share)
			SELECT id, ?, ? FROM videos WHERE id = ?`, userID, share, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
