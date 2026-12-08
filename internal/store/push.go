package store

// PushSub es la suscripción a notificaciones de un navegador.
type PushSub struct {
	Endpoint string
	UserID   int64
	P256dh   string
	Auth     string
}

// AddPushSub guarda (o actualiza) la suscripción de un navegador.
func (s *Store) AddPushSub(p PushSub) error {
	_, err := s.db.Exec(`INSERT INTO push_subs (endpoint, user_id, p256dh, auth, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET user_id = excluded.user_id, p256dh = excluded.p256dh, auth = excluded.auth`,
		p.Endpoint, p.UserID, p.P256dh, p.Auth, unix(s.now()))
	return err
}

// DeletePushSub borra una suscripción (si es de esa cuenta; userID 0 = cualquiera).
func (s *Store) DeletePushSub(endpoint string, userID int64) error {
	_, err := s.db.Exec(`DELETE FROM push_subs WHERE endpoint = ? AND (? = 0 OR user_id = ?)`, endpoint, userID, userID)
	return err
}

// PushSubs devuelve todas las suscripciones.
func (s *Store) PushSubs() ([]PushSub, error) {
	rows, err := s.db.Query(`SELECT endpoint, user_id, p256dh, auth FROM push_subs ORDER BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSub
	for rows.Next() {
		var p PushSub
		if err := rows.Scan(&p.Endpoint, &p.UserID, &p.P256dh, &p.Auth); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
