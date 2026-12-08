package store

import "time"

// AuditEntry es una acción del administrador (o un intento de entrar en su cuenta).
type AuditEntry struct {
	ID       int64
	At       time.Time
	Username string
	IP       string
	Kind     string
	Text     string
}

// AddAudit anota una acción y borra las de hace más de un año.
func (s *Store) AddAudit(username, ip, kind, text string) error {
	now := s.now()
	if _, err := s.db.Exec(`INSERT INTO audit (at, username, ip, kind, text) VALUES (?, ?, ?, ?, ?)`,
		unix(now), username, ip, kind, text); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM audit WHERE at < ?`, unix(now.AddDate(-1, 0, 0)))
	return err
}

// ListAudit devuelve las acciones más recientes (de un tipo, si kind no está vacío).
func (s *Store) ListAudit(kind string, limit, offset int) ([]AuditEntry, error) {
	q := `SELECT id, at, username, ip, kind, text FROM audit`
	var args []any
	if kind != "" {
		q += ` WHERE kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.Username, &e.IP, &e.Kind, &e.Text); err != nil {
			return nil, err
		}
		e.At = fromUnix(at)
		out = append(out, e)
	}
	return out, rows.Err()
}
