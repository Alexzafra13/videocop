package store

import (
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return now })
	return st, &now
}

func TestCreateAndAuthenticate(t *testing.T) {
	st, now := newTestStore(t)
	u, err := st.CreateUser("Lucas_92", "secreto123", false, now.AddDate(0, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser("lucas_92", "otra-clave", false, *now); err != ErrUsernameTaken {
		t.Fatalf("se esperaba usuario duplicado (sin distinguir mayúsculas), error: %v", err)
	}
	if _, err := st.Authenticate("lucas_92", "secreto123"); err != nil {
		t.Fatalf("login correcto falló: %v", err)
	}
	if _, err := st.Authenticate("lucas_92", "mala"); err != ErrNotFound {
		t.Fatalf("contraseña mala debería fallar: %v", err)
	}
	if _, err := st.Authenticate("nadie", "x"); err != ErrNotFound {
		t.Fatalf("usuario inexistente debería fallar: %v", err)
	}
	if !u.Subscribed(*now) || !u.HasAccess(*now) {
		t.Fatal("debería tener acceso")
	}
	if u.Subscribed(now.AddDate(0, 2, 0)) {
		t.Fatal("la suscripción no debería seguir vigente tras caducar")
	}
	if !u.HasAccess(now.AddDate(0, 2, 0)) {
		t.Fatal("tras caducar puede seguir entrando (para sus compras)")
	}
}

func TestExtendUser(t *testing.T) {
	st, now := newTestStore(t)
	// Vigente: se suma desde la fecha de fin.
	u, _ := st.CreateUser("a", "secreto123", false, now.AddDate(0, 0, 10))
	u, err := st.ExtendUser(u.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := now.AddDate(0, 0, 10).AddDate(0, 1, 0); !u.ExpiresAt.Equal(want) {
		t.Fatalf("fin = %v, se esperaba %v", u.ExpiresAt, want)
	}
	// Caducado: se suma desde hoy.
	v, _ := st.CreateUser("b", "secreto123", false, now.AddDate(0, 0, -20))
	v, _ = st.ExtendUser(v.ID, 1)
	if want := now.AddDate(0, 1, 0); !v.ExpiresAt.Equal(want) {
		t.Fatalf("fin = %v, se esperaba %v", v.ExpiresAt, want)
	}
}

func TestSingleSession(t *testing.T) {
	st, now := newTestStore(t)
	u, _ := st.CreateUser("a", "secreto123", false, now.AddDate(0, 1, 0))
	t1, err := st.CreateSession(u.ID, "1.1.1.1", "ua", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSession(t1, time.Hour); err != nil {
		t.Fatal("la primera sesión debería existir")
	}
	t2, _ := st.CreateSession(u.ID, "2.2.2.2", "ua", true)
	if _, err := st.GetSession(t1, time.Hour); err != ErrNotFound {
		t.Fatal("la primera sesión debería cerrarse al abrir otra")
	}
	if _, err := st.GetSession(t2, time.Hour); err != nil {
		t.Fatal("la segunda sesión debería existir")
	}
}

func TestSessionTTLAndPasswordChange(t *testing.T) {
	st, now := newTestStore(t)
	u, _ := st.CreateUser("a", "secreto123", false, now.AddDate(0, 1, 0))
	tok, _ := st.CreateSession(u.ID, "", "", true)
	*now = now.Add(2 * time.Hour)
	if _, err := st.GetSession(tok, time.Hour); err != ErrNotFound {
		t.Fatal("la sesión inactiva debería caducar")
	}
	tok, _ = st.CreateSession(u.ID, "", "", true)
	if err := st.SetPassword(u.ID, "nueva-clave-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSession(tok, time.Hour); err != ErrNotFound {
		t.Fatal("cambiar la contraseña debería cerrar las sesiones")
	}
}

func TestDisableClosesSessions(t *testing.T) {
	st, now := newTestStore(t)
	u, _ := st.CreateUser("a", "secreto123", false, now.AddDate(0, 1, 0))
	tok, _ := st.CreateSession(u.ID, "", "", true)
	if err := st.SetDisabled(u.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSession(tok, time.Hour); err != ErrNotFound {
		t.Fatal("desactivar debería cerrar las sesiones")
	}
	u, _ = st.GetUser(u.ID)
	if u.HasAccess(*now) || u.Subscribed(*now) {
		t.Fatal("una cuenta desactivada no debería tener acceso")
	}
}

func TestVideos(t *testing.T) {
	st, _ := newTestStore(t)
	v, err := st.CreateVideo("0123456789abcdef", "Título", "", "a.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Key) != 16 || v.Status != StatusQueued {
		t.Fatalf("vídeo mal creado: %+v", v)
	}
	list, _ := st.ListVideos(true, false)
	if len(list) != 0 {
		t.Fatal("un vídeo en cola no debe aparecer como publicado")
	}
	st.SetVideoProcessing(v.ID)
	st.SetVideoReady(v.ID, 12.5)
	list, _ = st.ListVideos(true, false)
	if len(list) != 1 || list[0].Duration != 12.5 {
		t.Fatalf("lista = %+v", list)
	}
}

// Una base de datos de la primera versión (sin la columna phone) se actualiza sola al abrirla.
func TestMigrateAddsPhone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vieja.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"phone", "alert", "alert_at", "role"} {
		if _, err := st.db.Exec(`ALTER TABLE users DROP COLUMN ` + c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.db.Exec(`ALTER TABLE purchases DROP COLUMN price_cents`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`DROP TABLE video_collaborators`); err != nil {
		t.Fatal(err)
	}
	st.Close()

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, err := st.CreateUser("ana", "clave-ana-1", false, time.Now().AddDate(0, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPhone(u.ID, "34600111222"); err != nil {
		t.Fatal(err)
	}
	if u, _ = st.GetUser(u.ID); u.Phone != "34600111222" {
		t.Fatalf("teléfono = %q", u.Phone)
	}
	at := time.Unix(1_800_000_000, 0)
	if err := st.SetAlert(u.ID, "aviso", at); err != nil {
		t.Fatal(err)
	}
	if u, _ = st.GetUser(u.ID); u.Alert != "aviso" || !u.AlertAt.Equal(at) {
		t.Fatalf("aviso = %q %v", u.Alert, u.AlertAt)
	}
	st.ClearAlert(u.ID)
	if u, _ = st.GetUser(u.ID); u.Alert != "" {
		t.Fatalf("el aviso debería haberse quitado")
	}
	if c, err := st.CreateCollaborator("colab", "clave-colab-1"); err != nil || !c.IsCollab() {
		t.Fatalf("colaborador tras migrar: %v", err)
	}
}

func TestPurchasesAndSale(t *testing.T) {
	st, _ := newTestStore(t)
	u, _ := st.CreateUser("compra", "clave-compra-1", false, time.Time{})
	if !u.PurchaseOnly() || u.Subscribed(time.Now()) {
		t.Fatal("una cuenta sin fecha es de solo compras")
	}
	v, _ := st.CreateVideo("0123456789abcdef", "Uno", "", "a.mp4")
	if v.Access != AccessSub || !v.InSubscription() || v.ForSale() {
		t.Fatalf("por defecto, incluido en la suscripción: %q", v.Access)
	}
	if err := st.UpdateVideoSale(v.ID, AccessBoth, 999); err != nil {
		t.Fatal(err)
	}
	v, _ = st.GetVideo(v.ID)
	if !v.ForSale() || !v.InSubscription() || v.PriceCents != 999 {
		t.Fatalf("venta: %+v", v)
	}
	if st.HasPurchase(u.ID, v.ID) {
		t.Fatal("aún no lo ha comprado")
	}
	st.AddPurchase(u.ID, v.ID)
	st.AddPurchase(u.ID, v.ID) // repetir no falla
	ids, _ := st.PurchasedIDs(u.ID)
	if !st.HasPurchase(u.ID, v.ID) || !ids[v.ID] || len(ids) != 1 {
		t.Fatalf("compras: %v", ids)
	}
	st.DeleteVideo(v.ID)
	if ids, _ := st.PurchasedIDs(u.ID); len(ids) != 0 {
		t.Fatal("al borrar el vídeo se borran sus compras")
	}
}

func TestPreviewAt(t *testing.T) {
	v := &Video{Duration: 100, PreviewStart: -1, PreviewLen: 8}
	if s, l := v.PreviewAt(); s != 15 || l != 8 {
		t.Fatalf("automático: %v %v", s, l)
	}
	v.PreviewStart = 97
	if s, l := v.PreviewAt(); s != 92 || l != 8 {
		t.Fatalf("al final: %v %v", s, l)
	}
	v.PreviewLen = 0
	if _, l := v.PreviewAt(); l != 0 {
		t.Fatal("sin vista previa")
	}
}
