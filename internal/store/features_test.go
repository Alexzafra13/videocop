package store

import (
	"path/filepath"
	"testing"
	"time"
)

// Una base de datos de una versión antigua (sin las columnas ni tablas nuevas)
// se actualiza sola, y lo que ya estaba publicado no se anuncia de golpe.
func TestMigrateFromOldVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vieja.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.CreateVideo("0123456789abcdef", "Antiguo", "", "a.mp4")
	st.SetVideoReady("0123456789abcdef", 30)
	for _, c := range []string{"access", "price_cents", "preview_start", "preview_len", "preview_ready", "tags", "kind", "publish_at", "notified"} {
		if _, err := st.db.Exec(`ALTER TABLE videos DROP COLUMN ` + c); err != nil {
			t.Fatalf("quitar %s: %v", c, err)
		}
	}
	for _, tb := range []string{"progress", "favorites", "audit", "logins", "push_subs", "photos", "payouts", "payments", "views"} {
		if _, err := st.db.Exec(`DROP TABLE ` + tb); err != nil {
			t.Fatalf("quitar %s: %v", tb, err)
		}
	}
	st.Close()

	st, err = Open(path)
	if err != nil {
		t.Fatal("abrir la base antigua:", err)
	}
	defer st.Close()
	v, err := st.GetVideo("0123456789abcdef")
	if err != nil || v.Access != AccessSub || v.IsAlbum() || !v.Ready() || !v.PublishAt.IsZero() {
		t.Fatalf("vídeo migrado: %+v %v", v, err)
	}
	if list, _ := st.VideosToNotify(0); len(list) != 0 {
		t.Fatal("lo publicado antes de los avisos no debería anunciarse")
	}
	// Abrirla otra vez no cambia nada (las migraciones se pueden repetir).
	st.Close()
	if st, err = Open(path); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListVideos(true, false); len(list) != 1 {
		t.Fatalf("lista tras reabrir: %d", len(list))
	}
}

func TestScheduleAndNotify(t *testing.T) {
	st, now := newTestStore(t)
	st.CreateVideo("aaaaaaaaaaaaaaaa", "Programado", "", "a.mp4")
	st.SetVideoReady("aaaaaaaaaaaaaaaa", 30)
	st.SetPublishAt("aaaaaaaaaaaaaaaa", now.Add(2*time.Hour))
	if list, _ := st.ListVideos(true, false); len(list) != 0 {
		t.Fatal("programado: no debería publicarse aún")
	}
	if list, _ := st.ListVideos(false, false); len(list) != 1 {
		t.Fatal("el panel sí debería verlo")
	}
	if list, _ := st.VideosToNotify(10 * time.Minute); len(list) != 0 {
		t.Fatal("no se anuncia antes de su fecha")
	}
	*now = now.Add(3 * time.Hour)
	list, _ := st.VideosToNotify(10 * time.Minute)
	if len(list) != 1 {
		t.Fatalf("ya publicado debería anunciarse: %d", len(list))
	}
	st.MarkNotified(list[0].ID)
	if list, _ = st.VideosToNotify(0); len(list) != 0 {
		t.Fatal("solo se anuncia una vez")
	}

	// Una galería sin fotos no se publica ni se anuncia.
	st.CreateAlbum("bbbbbbbbbbbbbbbb", "Galería", "")
	*now = now.Add(time.Hour)
	if list, _ = st.VideosToNotify(0); len(list) != 0 {
		t.Fatal("galería vacía")
	}
	st.AddPhoto("bbbbbbbbbbbbbbbb", 800, 600)
	if list, _ = st.VideosToNotify(0); len(list) != 1 || !list[0].IsAlbum() {
		t.Fatalf("galería con fotos: %+v", list)
	}
}

func TestProgressFavoritesAudit(t *testing.T) {
	st, now := newTestStore(t)
	u, _ := st.CreateUser("lucas", "clave-lucas-1", false, now.AddDate(0, 1, 0))
	st.CreateVideo("aaaaaaaaaaaaaaaa", "Uno", "", "a.mp4")
	st.SetProgress(u.ID, "aaaaaaaaaaaaaaaa", 42)
	st.SetProgress(u.ID, "aaaaaaaaaaaaaaaa", 50) // actualiza, no duplica
	pos, _, _ := st.Progress(u.ID)
	if len(pos) != 1 || pos["aaaaaaaaaaaaaaaa"] != 50 {
		t.Fatalf("progreso: %v", pos)
	}
	st.SetProgress(u.ID, "aaaaaaaaaaaaaaaa", 0)
	if pos, _, _ = st.Progress(u.ID); len(pos) != 0 {
		t.Fatal("terminado: debería borrarse")
	}
	if on, _ := st.ToggleFavorite(u.ID, "aaaaaaaaaaaaaaaa"); !on || !st.IsFavorite(u.ID, "aaaaaaaaaaaaaaaa") {
		t.Fatal("favorito")
	}
	if on, _ := st.ToggleFavorite(u.ID, "aaaaaaaaaaaaaaaa"); on {
		t.Fatal("quitar favorito")
	}

	st.AddAudit("admin", "1.2.3.4", "cuenta", "Antigua")
	*now = now.AddDate(1, 0, 1)
	st.AddAudit("admin", "1.2.3.4", "video", "Nueva")
	all, _ := st.ListAudit("", 10, 0)
	if len(all) != 1 || all[0].Text != "Nueva" {
		t.Fatalf("el registro debería guardar solo el último año: %+v", all)
	}
	if vids, _ := st.ListAudit("cuenta", 10, 0); len(vids) != 0 {
		t.Fatal("filtro por tipo")
	}
}

func TestLoginsAndPushSubs(t *testing.T) {
	st, now := newTestStore(t)
	u, _ := st.CreateUser("lucas", "clave-lucas-1", false, now.AddDate(0, 1, 0))
	st.AddLogin(u.ID, "83.45.0.0/16", "iPhone · Safari")
	*now = now.AddDate(0, 0, 31)
	st.AddLogin(u.ID, "90.1.0.0/16", "Android · Chrome") // borra los de hace más de 30 días
	ls, _ := st.LoginsSince(u.ID, time.Time{})
	if len(ls) != 1 || ls[0].Device != "Android · Chrome" {
		t.Fatalf("accesos: %+v", ls)
	}
	st.ClearLogins(u.ID)
	if ls, _ = st.LoginsSince(u.ID, time.Time{}); len(ls) != 0 {
		t.Fatal("borrar accesos")
	}

	sub := PushSub{Endpoint: "https://push.example/1", UserID: u.ID, P256dh: "a", Auth: "b"}
	st.AddPushSub(sub)
	sub.Auth = "c"
	st.AddPushSub(sub) // mismo navegador: se actualiza
	subs, _ := st.PushSubs()
	if len(subs) != 1 || subs[0].Auth != "c" {
		t.Fatalf("suscripciones: %+v", subs)
	}
	st.DeletePushSub(sub.Endpoint, u.ID+1) // de otra cuenta: no se borra
	if subs, _ = st.PushSubs(); len(subs) != 1 {
		t.Fatal("no debería borrar la suscripción de otra cuenta")
	}
	st.DeleteUser(u.ID)
	if subs, _ = st.PushSubs(); len(subs) != 0 {
		t.Fatal("al borrar la cuenta se borran sus suscripciones")
	}
}
