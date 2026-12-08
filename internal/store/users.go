package store

import (
	"database/sql"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID         int64
	Username   string
	IsAdmin    bool
	ExpiresAt  time.Time // fin del acceso (no aplica a administradores)
	Disabled   bool
	CreatedAt  time.Time
	LastSeenAt time.Time
	Phone      string    // WhatsApp del suscriptor, solo dígitos con prefijo de país (opcional)
	Alert      string    // aviso de actividad sospechosa (intento de descarga), vacío si no hay
	AlertAt    time.Time // cuándo se detectó por última vez
	Role       string    // RoleSubscriber o RoleCollaborator (los administradores usan IsAdmin)
	TOTPOn     bool      // verificación en dos pasos activada
	TOTPSecret string    // secreto TOTP (base32); pendiente de confirmar si TOTPOn es false
	hash       string
}

// Tipos de cuenta que no son de administrador.
const (
	RoleSubscriber   = ""       // suscriptor o cuenta de solo compras
	RoleCollaborator = "collab" // colaborador: ve sus vídeos y sus ventas
)

// IsCollab indica si es una cuenta de colaborador.
func (u *User) IsCollab() bool { return !u.IsAdmin && u.Role == RoleCollaborator }

// HasAccess indica si la cuenta puede entrar en la web (activa). Lo que puede
// ver dentro depende de su suscripción y de sus compras.
func (u *User) HasAccess(now time.Time) bool {
	return u.IsAdmin || !u.Disabled
}

// Subscribed indica si la suscripción está vigente. Una cuenta sin fecha de
// fin (cero) es «solo compras»: nunca ha tenido suscripción.
func (u *User) Subscribed(now time.Time) bool {
	if u.IsAdmin {
		return true
	}
	return !u.Disabled && !u.ExpiresAt.IsZero() && now.Before(u.ExpiresAt)
}

// PurchaseOnly indica que la cuenta no tiene suscripción, solo compras.
func (u *User) PurchaseOnly() bool { return !u.IsAdmin && !u.IsCollab() && u.ExpiresAt.IsZero() }

// Hash de referencia para comparar cuando el usuario no existe y que el
// tiempo de respuesta no revele si un nombre de usuario existe.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("contraseña-de-relleno"), bcrypt.DefaultCost)

const userCols = `id, username, password_hash, is_admin, expires_at, disabled, created_at, last_seen_at, phone, alert, alert_at, role, totp_secret, totp_on`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var isAdmin, disabled, totpOn int
	var exp, created, seen, alertAt int64
	if err := row.Scan(&u.ID, &u.Username, &u.hash, &isAdmin, &exp, &disabled, &created, &seen, &u.Phone, &u.Alert, &alertAt, &u.Role,
		&u.TOTPSecret, &totpOn); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.IsAdmin = isAdmin == 1
	u.Disabled = disabled == 1
	u.ExpiresAt = fromUnix(exp)
	u.CreatedAt = fromUnix(created)
	u.LastSeenAt = fromUnix(seen)
	u.AlertAt = fromUnix(alertAt)
	u.TOTPOn = totpOn == 1
	return &u, nil
}

func (s *Store) CreateUser(username, password string, isAdmin bool, expiresAt time.Time) (*User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	res, err := s.db.Exec(`INSERT INTO users (username, password_hash, is_admin, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		username, string(hash), boolInt(isAdmin), unix(expiresAt), unix(s.now()))
	if isUniqueErr(err) {
		return nil, ErrUsernameTaken
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetUser(id)
}

func (s *Store) GetUser(id int64) (*User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) GetUserByUsername(username string) (*User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE username = ?`, username))
}

// Authenticate devuelve el usuario si la contraseña es correcta.
func (s *Store) Authenticate(username, password string) (*User, error) {
	u, err := s.GetUserByUsername(username)
	if errors.Is(err, ErrNotFound) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.hash), []byte(password)) != nil {
		return nil, ErrNotFound
	}
	return u, nil
}

func (s *Store) CountAdmins() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin = 1`).Scan(&n)
	return n, err
}

// CreateCollaborator crea una cuenta de colaborador (sin suscripción: ve los
// vídeos en los que participa y sus ventas).
func (s *Store) CreateCollaborator(username, password string) (*User, error) {
	u, err := s.CreateUser(username, password, false, time.Time{})
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(`UPDATE users SET role = ? WHERE id = ?`, RoleCollaborator, u.ID); err != nil {
		return nil, err
	}
	u.Role = RoleCollaborator
	return u, nil
}

// ListSubscribers devuelve los suscriptores y cuentas de solo compras, los que caducan antes primero.
func (s *Store) ListSubscribers() ([]*User, error) {
	return s.listUsers(`SELECT `+userCols+` FROM users WHERE is_admin = 0 AND role = ? ORDER BY expires_at ASC, username ASC`, RoleSubscriber)
}

// ListCollaborators devuelve las cuentas de colaborador por orden alfabético.
func (s *Store) ListCollaborators() ([]*User, error) {
	return s.listUsers(`SELECT `+userCols+` FROM users WHERE is_admin = 0 AND role = ? ORDER BY username ASC`, RoleCollaborator)
}

func (s *Store) listUsers(q string, args ...any) ([]*User, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ExtendUser amplía el acceso: desde la fecha de fin si sigue vigente, o desde hoy si ya caducó.
func (s *Store) ExtendUser(id int64, months int) (*User, error) {
	u, err := s.GetUser(id)
	if err != nil {
		return nil, err
	}
	base := u.ExpiresAt
	if now := s.now(); base.Before(now) {
		base = now
	}
	_, err = s.db.Exec(`UPDATE users SET expires_at = ? WHERE id = ? AND is_admin = 0`, unix(base.AddDate(0, months, 0)), id)
	if err != nil {
		return nil, err
	}
	return s.GetUser(id)
}

func (s *Store) SetExpiry(id int64, t time.Time) error {
	return s.execOne(`UPDATE users SET expires_at = ? WHERE id = ? AND is_admin = 0`, unix(t), id)
}

// SetPhone guarda el WhatsApp del suscriptor (vacío para quitarlo).
func (s *Store) SetPhone(id int64, phone string) error {
	return s.execOne(`UPDATE users SET phone = ? WHERE id = ? AND is_admin = 0`, phone, id)
}

func (s *Store) SetDisabled(id int64, disabled bool) error {
	if err := s.execOne(`UPDATE users SET disabled = ? WHERE id = ? AND is_admin = 0`, boolInt(disabled), id); err != nil {
		return err
	}
	if disabled {
		return s.DeleteUserSessions(id)
	}
	return nil
}

func (s *Store) SetPassword(id int64, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := s.execOne(`UPDATE users SET password_hash = ? WHERE id = ?`, string(hash), id); err != nil {
		return err
	}
	return s.DeleteUserSessions(id)
}

func (s *Store) DeleteUser(id int64) error {
	return s.execOne(`DELETE FROM users WHERE id = ? AND is_admin = 0`, id)
}

func (s *Store) execOne(query string, args ...any) error {
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetAlert anota en la cuenta un aviso de actividad sospechosa para el panel.
func (s *Store) SetAlert(id int64, alert string, at time.Time) error {
	return s.execOne(`UPDATE users SET alert = ?, alert_at = ? WHERE id = ? AND is_admin = 0`, alert, at.Unix(), id)
}

// ClearAlert quita el aviso de actividad sospechosa.
func (s *Store) ClearAlert(id int64) error {
	return s.execOne(`UPDATE users SET alert = '', alert_at = 0 WHERE id = ? AND is_admin = 0`, id)
}

// RenameUser cambia el nombre de usuario.
func (s *Store) RenameUser(id int64, username string) error {
	err := s.execOne(`UPDATE users SET username = ? WHERE id = ?`, username, id)
	if isUniqueErr(err) {
		return ErrUsernameTaken
	}
	return err
}
