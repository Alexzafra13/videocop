package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"plataforma/internal/store"
)

// browser hace de navegador suscrito: tiene sus claves y sabe descifrar.
type browser struct {
	priv *ecdh.PrivateKey
	auth []byte
}

func newBrowser(t *testing.T) *browser {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return &browser{priv: k, auth: auth}
}

func (b *browser) p256dh() string  { return b64.EncodeToString(b.priv.PublicKey().Bytes()) }
func (b *browser) authKey() string { return b64.EncodeToString(b.auth) }

// decrypt sigue RFC 8291 del lado del navegador.
func (b *browser) decrypt(t *testing.T, body []byte) []byte {
	t.Helper()
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if rs != 4096 || idlen != 65 {
		t.Fatalf("cabecera rara: rs=%d idlen=%d", rs, idlen)
	}
	asPubBytes := body[21 : 21+idlen]
	asPub, err := ecdh.P256().NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := b.priv.ECDH(asPub)
	ikm, _ := hkdf.Key(sha256.New, shared, b.auth, "WebPush: info\x00"+string(b.priv.PublicKey().Bytes())+string(asPubBytes), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatal("no se puede descifrar:", err)
	}
	if plain[len(plain)-1] != 0x02 {
		t.Fatal("falta el delimitador del último registro")
	}
	return plain[:len(plain)-1]
}

func TestPushCrypto(t *testing.T) {
	b := newBrowser(t)
	body, err := encryptPush([]byte(`{"hola":"mundo"}`), b.p256dh(), b.authKey())
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b.decrypt(t, body)); got != `{"hola":"mundo"}` {
		t.Fatalf("descifrado: %q", got)
	}

	// El JWT de VAPID tiene que verificarse con la clave pública que se publica.
	saved, _ := newVAPID()
	keys, err := parseVAPID(saved)
	if err != nil {
		t.Fatal(err)
	}
	authz, err := keys.vapidAuth("https://push.example.com/abc", "mailto:a@b.c", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	checkVAPID(t, authz, keys.public, "https://push.example.com")
}

func checkVAPID(t *testing.T, authz, wantKey, wantAud string) {
	t.Helper()
	parts := strings.SplitN(strings.TrimPrefix(authz, "vapid t="), ", k=", 2)
	if len(parts) != 2 || parts[1] != wantKey {
		t.Fatalf("cabecera Authorization: %q", authz)
	}
	seg := strings.Split(parts[0], ".")
	pub, _ := decodeB64(parts[1])
	pk := &ecdsa.PublicKey{X: new(big.Int).SetBytes(pub[1:33]), Y: new(big.Int).SetBytes(pub[33:])}
	pk.Curve = ecdhCurve()
	sig, _ := decodeB64(seg[2])
	h := sha256.Sum256([]byte(seg[0] + "." + seg[1]))
	if !ecdsa.Verify(pk, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("la firma VAPID no es válida")
	}
	claims, _ := decodeB64(seg[1])
	var c map[string]any
	json.Unmarshal(claims, &c)
	if c["aud"] != wantAud {
		t.Fatalf("aud = %v", c["aud"])
	}
}

func TestPushNotifyNew(t *testing.T) {
	e := newEnv(t)
	sub, _ := e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	old, _ := e.st.CreateUser("ana", "clave-ana-12", false, e.now.AddDate(0, -1, 0)) // caducada
	bLucas, bAna := newBrowser(t), newBrowser(t)

	var mu sync.Mutex
	got := map[string][]byte{}
	var authz string
	push := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[r.URL.Path] = body
		authz = r.Header.Get("Authorization")
		mu.Unlock()
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/gone" {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.WriteHeader(201)
	}))
	defer push.Close()
	e.s.pushClient = push.Client()

	// Lucas se suscribe desde la web.
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	tok := e.csrf(c, "/")
	res, _ := e.get(c, "/push/key")
	if res.StatusCode != 200 {
		t.Fatalf("clave: %d", res.StatusCode)
	}
	res, _ = c.PostForm(e.srv.URL+"/push/subscribe", url.Values{"csrf": {tok}, "endpoint": {push.URL + "/lucas"},
		"p256dh": {bLucas.p256dh()}, "auth": {bLucas.authKey()}})
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("suscribirse: %d", res.StatusCode)
	}
	if res, _ := c.PostForm(e.srv.URL+"/push/subscribe", url.Values{"csrf": {tok}, "endpoint": {"http://inseguro/x"},
		"p256dh": {bLucas.p256dh()}, "auth": {bLucas.authKey()}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("endpoint http: %d", res.StatusCode)
	}
	e.st.AddPushSub(store.PushSub{Endpoint: push.URL + "/ana", UserID: old.ID, P256dh: bAna.p256dh(), Auth: bAna.authKey()})
	e.st.AddPushSub(store.PushSub{Endpoint: push.URL + "/gone", UserID: sub.ID, P256dh: bLucas.p256dh(), Auth: bLucas.authKey()})

	// Un vídeo recién subido espera unos minutos antes de anunciarse.
	e.readyVideo(vid)
	e.s.notifyNew(context.Background())
	if len(got) != 0 {
		t.Fatal("no debería avisar nada más subirlo")
	}
	*e.now = e.now.Add(notifyGrace + time.Minute)
	e.s.notifyNew(context.Background())

	body, ok := got["/lucas"]
	if !ok {
		t.Fatal("Lucas debería recibir el aviso")
	}
	var msg pushMessage
	json.Unmarshal(bLucas.decrypt(t, body), &msg)
	if msg.URL != "/v/"+vid || !strings.HasPrefix(msg.Body, "Nuevo vídeo") {
		t.Fatalf("aviso: %+v", msg)
	}
	if _, ok := got["/ana"]; ok {
		t.Fatal("una cuenta caducada no debería recibir avisos de vídeos de suscripción")
	}
	keys, _ := e.s.vapid()
	checkVAPID(t, authz, keys.public, push.URL)
	subs, _ := e.st.PushSubs()
	for _, s := range subs {
		if strings.HasSuffix(s.Endpoint, "/gone") {
			t.Fatal("la suscripción caducada (410) debería borrarse")
		}
	}

	// No se repite.
	got = map[string][]byte{}
	e.s.notifyNew(context.Background())
	if len(got) != 0 {
		t.Fatal("no debería avisar dos veces")
	}

	// Darse de baja.
	c.PostForm(e.srv.URL+"/push/unsubscribe", url.Values{"csrf": {tok}, "endpoint": {push.URL + "/lucas"}})
	if subs, _ := e.st.PushSubs(); len(subs) != 1 {
		t.Fatalf("debería quedar solo la de Ana: %d", len(subs))
	}
	if res, _ := e.get(c, "/sw.js"); res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "javascript") {
		t.Fatal("falta el service worker")
	}
}

// Vector de prueba de RFC 8291, sección 5.
func TestPushRFC8291Vector(t *testing.T) {
	asPrivBytes, _ := decodeB64("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	asPriv, err := ecdh.P256().NewPrivateKey(asPrivBytes)
	if err != nil {
		t.Fatal(err)
	}
	salt, _ := decodeB64("DGv6ra1nlYgDCS1FRnbzlw")
	body, err := encryptPushWith([]byte("When I grow up, I want to be a watermelon"),
		"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		"BTBZMqHH6r4Tts7J_aSIgg", asPriv, salt)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := b64.EncodeToString(body); got != want {
		t.Fatalf("no coincide con el RFC:\n%s\n%s", got, want)
	}
}
