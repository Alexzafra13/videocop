// Package store guarda usuarios, sesiones y vídeos en SQLite.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("no encontrado")
var ErrUsernameTaken = errors.New("ese usuario ya existe")

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Una sola conexión: evita bloqueos de escritura y para este volumen sobra.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrando la base de datos: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// SetClock permite fijar la hora en los tests.
func (s *Store) SetClock(f func() time.Time) { s.now = f }

func (s *Store) Now() time.Time { return s.now() }

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY,
	username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	is_admin      INTEGER NOT NULL DEFAULT 0,
	expires_at    INTEGER NOT NULL DEFAULT 0,
	disabled      INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL,
	last_seen_at  INTEGER NOT NULL DEFAULT 0,
	phone         TEXT NOT NULL DEFAULT '',
	alert         TEXT NOT NULL DEFAULT '',
	alert_at      INTEGER NOT NULL DEFAULT 0,
	role          TEXT NOT NULL DEFAULT '',
	totp_secret   TEXT NOT NULL DEFAULT '',
	totp_on       INTEGER NOT NULL DEFAULT 0,
	totp_last     INTEGER NOT NULL DEFAULT 0,
	recovery      TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash   TEXT PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	csrf         TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL,
	ip           TEXT NOT NULL DEFAULT '',
	user_agent   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS sessions_user ON sessions(user_id);
CREATE TABLE IF NOT EXISTS videos (
	id           TEXT PRIMARY KEY,
	title        TEXT NOT NULL,
	description  TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL,
	progress     INTEGER NOT NULL DEFAULT 0,
	duration     REAL NOT NULL DEFAULT 0,
	error        TEXT NOT NULL DEFAULT '',
	enc_key      BLOB NOT NULL,
	source_name  TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL,
	access       TEXT NOT NULL DEFAULT 'sub',
	price_cents  INTEGER NOT NULL DEFAULT 0,
	preview_start REAL NOT NULL DEFAULT -1,
	preview_len  REAL NOT NULL DEFAULT 8,
	preview_ready INTEGER NOT NULL DEFAULT 0,
	tags         TEXT NOT NULL DEFAULT '',
	kind         TEXT NOT NULL DEFAULT '',
	publish_at   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS videos_created ON videos(created_at);
CREATE TABLE IF NOT EXISTS photos (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	album_id   TEXT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
	pos        INTEGER NOT NULL DEFAULT 0,
	width      INTEGER NOT NULL DEFAULT 0,
	height     INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS photos_album ON photos(album_id, pos);
CREATE TABLE IF NOT EXISTS purchases (
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	video_id   TEXT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	price_cents INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, video_id)
);
CREATE INDEX IF NOT EXISTS purchases_video ON purchases(video_id);
CREATE TABLE IF NOT EXISTS video_collaborators (
	video_id TEXT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
	user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	share    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (video_id, user_id)
);
CREATE INDEX IF NOT EXISTS video_collaborators_user ON video_collaborators(user_id);
CREATE TABLE IF NOT EXISTS consents (
	id         INTEGER PRIMARY KEY,
	video_id   TEXT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
	person     TEXT NOT NULL,
	kind       TEXT NOT NULL,
	file       TEXT NOT NULL,
	orig_name  TEXT NOT NULL DEFAULT '',
	size       INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS consents_video ON consents(video_id);
CREATE TABLE IF NOT EXISTS payments (
	id           INTEGER PRIMARY KEY,
	user_id      INTEGER REFERENCES users(id) ON DELETE SET NULL,
	username     TEXT NOT NULL DEFAULT '',
	months       INTEGER NOT NULL DEFAULT 0,
	amount_cents INTEGER NOT NULL,
	note         TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS payments_created ON payments(created_at);
CREATE TABLE IF NOT EXISTS payouts (
	id           INTEGER PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	amount_cents INTEGER NOT NULL,
	note         TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS payouts_user ON payouts(user_id);
CREATE TABLE IF NOT EXISTS views (
	video_id TEXT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
	user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	day      TEXT NOT NULL,
	PRIMARY KEY (video_id, user_id, day)
);
CREATE INDEX IF NOT EXISTS views_day ON views(day);
CREATE TABLE IF NOT EXISTS progress (
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	video_id   TEXT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
	pos        REAL NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, video_id)
);
CREATE TABLE IF NOT EXISTS favorites (
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	video_id   TEXT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, video_id)
);
CREATE TABLE IF NOT EXISTS audit (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	at       INTEGER NOT NULL,
	username TEXT NOT NULL DEFAULT '',
	ip       TEXT NOT NULL DEFAULT '',
	kind     TEXT NOT NULL DEFAULT '',
	text     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS audit_at ON audit(at);
CREATE TABLE IF NOT EXISTS push_subs (
	endpoint   TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	p256dh     TEXT NOT NULL,
	auth       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS push_subs_user ON push_subs(user_id);
CREATE TABLE IF NOT EXISTS logins (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	at      INTEGER NOT NULL,
	net     TEXT NOT NULL,
	device  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS logins_user ON logins(user_id, at);
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`

func (s *Store) migrate() error {
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	// Columnas añadidas después de la primera versión (bases de datos existentes).
	for _, c := range [][3]string{
		{"users", "phone", "TEXT NOT NULL DEFAULT ''"},
		{"users", "alert", "TEXT NOT NULL DEFAULT ''"},
		{"users", "alert_at", "INTEGER NOT NULL DEFAULT 0"},
		{"users", "role", "TEXT NOT NULL DEFAULT ''"},
		{"users", "totp_secret", "TEXT NOT NULL DEFAULT ''"},
		{"users", "totp_on", "INTEGER NOT NULL DEFAULT 0"},
		{"users", "totp_last", "INTEGER NOT NULL DEFAULT 0"},
		{"users", "recovery", "TEXT NOT NULL DEFAULT ''"},
		{"purchases", "price_cents", "INTEGER NOT NULL DEFAULT 0"},
		{"videos", "access", "TEXT NOT NULL DEFAULT 'sub'"},
		{"videos", "price_cents", "INTEGER NOT NULL DEFAULT 0"},
		{"videos", "preview_start", "REAL NOT NULL DEFAULT -1"},
		{"videos", "preview_len", "REAL NOT NULL DEFAULT 8"},
		{"videos", "preview_ready", "INTEGER NOT NULL DEFAULT 0"},
		{"videos", "tags", "TEXT NOT NULL DEFAULT ''"},
		{"videos", "kind", "TEXT NOT NULL DEFAULT ''"},
		{"videos", "publish_at", "INTEGER NOT NULL DEFAULT 0"},
		{"videos", "notified", "INTEGER NOT NULL DEFAULT 0"},
	} {
		added, err := s.addColumn(c[0], c[1], c[2])
		if err != nil {
			return err
		}
		// Lo que ya estaba publicado antes de los avisos no se anuncia de golpe.
		if added && c[1] == "notified" {
			if _, err := s.db.Exec(`UPDATE videos SET notified = 1`); err != nil {
				return err
			}
		}
	}
	return nil
}

// addColumn añade una columna si la tabla todavía no la tiene (added indica si la ha añadido).
func (s *Store) addColumn(table, column, def string) (added bool, err error) {
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == column {
			return false, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	rows.Close()
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + def)
	return err == nil, err
}

// GetSetting devuelve un ajuste o def si no existe.
func (s *Store) GetSetting(key, def string) string {
	var v string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Backup copia la base de datos a otro archivo de forma consistente.
func (s *Store) Backup(dest string) error {
	_, err := s.db.Exec("VACUUM INTO ?", dest)
	return err
}

// ---------- utilidades ----------

func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
