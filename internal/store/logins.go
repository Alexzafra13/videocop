package store

import "time"

// LoginPlace es un inicio de sesión: desde qué red y qué tipo de aparato.
type LoginPlace struct {
	At     time.Time
	Net    string
	Device string
}

// AddLogin anota un inicio de sesión y borra los de hace más de 30 días.
func (s *Store) AddLogin(userID int64, net, device string) error {
	now := s.now()
	if _, err := s.db.Exec(`INSERT INTO logins (user_id, at, net, device) VALUES (?, ?, ?, ?)`,
		userID, unix(now), net, device); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM logins WHERE at < ?`, unix(now.AddDate(0, 0, -30)))
	return err
}

// LoginsSince: los inicios de sesión de la cuenta desde since, el más reciente primero.
func (s *Store) LoginsSince(userID int64, since time.Time) ([]LoginPlace, error) {
	rows, err := s.db.Query(`SELECT at, net, device FROM logins WHERE user_id = ? AND at >= ? ORDER BY at DESC`,
		userID, unix(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoginPlace
	for rows.Next() {
		var l LoginPlace
		var at int64
		if err := rows.Scan(&at, &l.Net, &l.Device); err != nil {
			return nil, err
		}
		l.At = time.Unix(at, 0)
		out = append(out, l)
	}
	return out, rows.Err()
}

// ClearLogins olvida los inicios de sesión de la cuenta (al reactivarla o quitarle el aviso).
func (s *Store) ClearLogins(userID int64) error {
	_, err := s.db.Exec(`DELETE FROM logins WHERE user_id = ?`, userID)
	return err
}
