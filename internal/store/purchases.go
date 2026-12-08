package store

// Compras sueltas: qué vídeos de venta ha comprado cada cuenta. Los pagos se
// acuerdan fuera de la web (WhatsApp, Bizum, transferencia…) y el
// administrador da el acceso desde el panel.

// AddPurchase da acceso a un vídeo comprado (no falla si ya lo tenía). Guarda
// el precio que tenía el vídeo en ese momento, para las cuentas de ventas.
func (s *Store) AddPurchase(userID int64, videoID string) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO purchases (user_id, video_id, created_at, price_cents)
		VALUES (?, ?, ?, (SELECT price_cents FROM videos WHERE id = ?))`,
		userID, videoID, unix(s.now()), videoID)
	return err
}

// RemovePurchase retira el acceso a un vídeo comprado.
func (s *Store) RemovePurchase(userID int64, videoID string) error {
	_, err := s.db.Exec(`DELETE FROM purchases WHERE user_id = ? AND video_id = ?`, userID, videoID)
	return err
}

// HasPurchase indica si la cuenta compró ese vídeo.
func (s *Store) HasPurchase(userID int64, videoID string) bool {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM purchases WHERE user_id = ? AND video_id = ?`, userID, videoID).Scan(&n)
	return n > 0
}

// PurchasedIDs devuelve los vídeos comprados por la cuenta.
func (s *Store) PurchasedIDs(userID int64) (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT video_id FROM purchases WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		m[id] = true
	}
	return m, rows.Err()
}

// PurchasesByUser devuelve, por cuenta, los vídeos comprados (para el panel).
func (s *Store) PurchasesByUser() (map[int64][]string, error) {
	rows, err := s.db.Query(`SELECT user_id, video_id FROM purchases ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[int64][]string{}
	for rows.Next() {
		var u int64
		var v string
		if err := rows.Scan(&u, &v); err != nil {
			return nil, err
		}
		m[u] = append(m[u], v)
	}
	return m, rows.Err()
}
