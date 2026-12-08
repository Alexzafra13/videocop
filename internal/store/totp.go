package store

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// Verificación en dos pasos (TOTP) de los administradores.

// SetTOTPPending guarda un secreto nuevo sin activarlo (hasta confirmar un código).
func (s *Store) SetTOTPPending(id int64, secret string) error {
	return s.execOne(`UPDATE users SET totp_secret = ?, totp_on = 0, totp_last = 0, recovery = '' WHERE id = ?`, secret, id)
}

// EnableTOTP activa la verificación y guarda los códigos de recuperación (solo su hash).
func (s *Store) EnableTOTP(id int64, step int64, recovery []string) error {
	hashes := make([]string, len(recovery))
	for i, c := range recovery {
		hashes[i] = recoveryHash(c)
	}
	return s.execOne(`UPDATE users SET totp_on = 1, totp_last = ?, recovery = ? WHERE id = ? AND totp_secret <> ''`,
		step, strings.Join(hashes, ","), id)
}

func (s *Store) DisableTOTP(id int64) error {
	return s.execOne(`UPDATE users SET totp_secret = '', totp_on = 0, totp_last = 0, recovery = '' WHERE id = ?`, id)
}

// UseTOTPStep anota el intervalo usado; falla si ya se usó (un código no vale dos veces).
func (s *Store) UseTOTPStep(id int64, step int64) bool {
	res, err := s.db.Exec(`UPDATE users SET totp_last = ? WHERE id = ? AND totp_last < ?`, step, id, step)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// UseRecoveryCode gasta un código de recuperación si es válido.
func (s *Store) UseRecoveryCode(id int64, code string) bool {
	var list string
	if err := s.db.QueryRow(`SELECT recovery FROM users WHERE id = ?`, id).Scan(&list); err != nil || list == "" {
		return false
	}
	want := recoveryHash(code)
	hashes := strings.Split(list, ",")
	for i, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(want)) == 1 {
			rest := append(hashes[:i:i], hashes[i+1:]...)
			_, err := s.db.Exec(`UPDATE users SET recovery = ? WHERE id = ?`, strings.Join(rest, ","), id)
			return err == nil
		}
	}
	return false
}

// RecoveryLeft cuenta los códigos de recuperación sin usar.
func (s *Store) RecoveryLeft(id int64) int {
	var list string
	s.db.QueryRow(`SELECT recovery FROM users WHERE id = ?`, id).Scan(&list)
	if list == "" {
		return 0
	}
	return strings.Count(list, ",") + 1
}

func recoveryHash(code string) string {
	c := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(code))
	h := sha256.Sum256([]byte("recovery:" + c))
	return hex.EncodeToString(h[:])
}
