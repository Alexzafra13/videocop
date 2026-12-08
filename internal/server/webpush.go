package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Web Push (RFC 8030) con claves VAPID (RFC 8292) y el contenido cifrado con
// aes128gcm (RFC 8291). Solo con la biblioteca estándar: así no hace falta
// ninguna dependencia externa.

var b64 = base64.RawURLEncoding

// decodeB64 acepta base64 de URL o normal, con o sin relleno (los navegadores
// no se ponen de acuerdo).
func decodeB64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	return b64.DecodeString(s)
}

// vapidKeys es la pareja de claves con la que el servidor firma los avisos.
type vapidKeys struct {
	priv   *ecdsa.PrivateKey
	public string // punto sin comprimir en base64 de URL, para el navegador
}

// parseVAPID lee la clave privada guardada (el escalar en base64 de URL).
func parseVAPID(saved string) (*vapidKeys, error) {
	d, err := decodeB64(saved)
	if err != nil || len(d) != 32 {
		return nil, errors.New("clave VAPID no válida")
	}
	ek, err := ecdh.P256().NewPrivateKey(d)
	if err != nil {
		return nil, err
	}
	pub := ek.PublicKey().Bytes() // 0x04 || X || Y
	priv := &ecdsa.PrivateKey{D: new(big.Int).SetBytes(d)}
	priv.PublicKey.Curve = elliptic.P256()
	priv.PublicKey.X = new(big.Int).SetBytes(pub[1:33])
	priv.PublicKey.Y = new(big.Int).SetBytes(pub[33:])
	return &vapidKeys{priv: priv, public: b64.EncodeToString(pub)}, nil
}

// newVAPID crea una clave privada nueva (para guardarla en los ajustes).
func newVAPID() (string, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(k.Bytes()), nil
}

// vapidAuth firma el JWT para el servicio de avisos del endpoint.
func (k *vapidKeys) vapidAuth(endpoint, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("endpoint no válido")
	}
	header := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	signing := header + "." + b64.EncodeToString(claims)
	h := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signing + "." + b64.EncodeToString(sig) + ", k=" + k.public, nil
}

// encryptPush cifra el mensaje para el navegador (RFC 8291, un solo registro).
func encryptPush(payload []byte, p256dh, authSecret string) ([]byte, error) {
	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encryptPushWith(payload, p256dh, authSecret, asPriv, salt)
}

// encryptPushWith cifra con la clave efímera y la sal dadas (para probar con los vectores del RFC).
func encryptPushWith(payload []byte, p256dh, authSecret string, asPriv *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	uaPubBytes, err := decodeB64(p256dh)
	if err != nil {
		return nil, err
	}
	auth, err := decodeB64(authSecret)
	if err != nil || len(auth) != 16 {
		return nil, errors.New("secreto de la suscripción no válido")
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, err
	}
	asPub := asPriv.PublicKey().Bytes()
	shared, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	keyInfo := "WebPush: info\x00" + string(uaPubBytes) + string(asPub)
	ikm, err := hkdf.Key(sha256.New, shared, auth, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain := append(append([]byte{}, payload...), 0x02) // 0x02: último registro
	var out bytes.Buffer
	out.Write(salt)
	binary.Write(&out, binary.BigEndian, uint32(4096))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(gcm.Seal(nil, nonce, plain, nil))
	return out.Bytes(), nil
}

// errGone: el navegador ya no está suscrito (hay que borrar la suscripción).
var errGone = errors.New("suscripción caducada")

// sendPush envía un aviso cifrado a una suscripción.
func sendPush(ctx context.Context, client *http.Client, keys *vapidKeys, subject, endpoint, p256dh, auth string, payload []byte) error {
	body, err := encryptPush(payload, p256dh, auth)
	if err != nil {
		return err
	}
	authz, err := keys.vapidAuth(endpoint, subject, time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", authz)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "normal")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return errGone
	case res.StatusCode >= 300:
		return fmt.Errorf("el servicio de avisos respondió %d", res.StatusCode)
	}
	return nil
}

func ecdhCurve() elliptic.Curve { return elliptic.P256() }
