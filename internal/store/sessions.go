package store

import (
	"database/sql"
	"errors"
	"time"
)

type Session struct {
	TokenHash string
	CSRF      string
	User      *User
	CreatedAt time.Time
	LastSeen  time.Time
}

// ShortCode es un identificador corto de la sesión, útil en la marca de agua.
func (s *Session) ShortCode() string {
	if len(s.TokenHash) < 6 {
		return s.TokenHash
	}
	return s.TokenHash[:6]
}

// CreateSession crea una sesión y devuelve el token en claro (solo se guarda su hash).
// Si single es true, se cierran las demás sesiones del usuario.
func (s *Store) CreateSession(userID int64, ip, userAgent string, single bool) (string, error) {
	token := RandomToken(32)
	now := unix(s.now())
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if single {
		if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(`INSERT INTO sessions (token_hash, user_id, csrf, created_at, last_seen_at, ip, user_agent) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		hashToken(token), userID, RandomToken(24), now, now, ip, userAgent); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE users SET last_seen_at = ? WHERE id = ?`, now, userID); err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// GetSession busca la sesión del token. Devuelve ErrNotFound si no existe o lleva
// más de ttl sin usarse.
func (s *Store) GetSession(token string, ttl time.Duration) (*Session, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	row := s.db.QueryRow(`SELECT s.token_hash, s.csrf, s.created_at, s.last_seen_at,
		u.id, u.username, u.password_hash, u.is_admin, u.expires_at, u.disabled, u.created_at, u.last_seen_at, u.phone, u.alert, u.role
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`, hashToken(token))
	var sess Session
	var created, seen int64
	var u User
	var isAdmin, disabled int
	var exp, ucreated, useen int64
	err := row.Scan(&sess.TokenHash, &sess.CSRF, &created, &seen,
		&u.ID, &u.Username, &u.hash, &isAdmin, &exp, &disabled, &ucreated, &useen, &u.Phone, &u.Alert, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.IsAdmin, u.Disabled = isAdmin == 1, disabled == 1
	u.ExpiresAt, u.CreatedAt, u.LastSeenAt = fromUnix(exp), fromUnix(ucreated), fromUnix(useen)
	sess.User = &u
	sess.CreatedAt, sess.LastSeen = fromUnix(created), fromUnix(seen)

	now := s.now()
	if now.Sub(sess.LastSeen) > ttl {
		s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, sess.TokenHash)
		return nil, ErrNotFound
	}
	// Actualiza la última actividad como mucho una vez por minuto.
	if now.Sub(sess.LastSeen) > time.Minute {
		s.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, unix(now), sess.TokenHash)
		s.db.Exec(`UPDATE users SET last_seen_at = ? WHERE id = ?`, unix(now), u.ID)
	}
	return &sess, nil
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteUserSessions(userID int64) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// CleanupSessions borra sesiones inactivas.
func (s *Store) CleanupSessions(ttl time.Duration) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE last_seen_at < ?`, unix(s.now().Add(-ttl)))
	return err
}

// CountUserSessions cuenta las sesiones abiertas de una cuenta.
func (s *Store) CountUserSessions(userID int64) int {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, userID).Scan(&n)
	return n
}

// DeleteOtherSessions cierra todas las sesiones de la cuenta menos la indicada.
func (s *Store) DeleteOtherSessions(userID int64, keepHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, keepHash)
	return err
}
