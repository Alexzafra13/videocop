package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLowDisk(t *testing.T) {
	const gb = 1 << 30
	for _, c := range []struct {
		free, total uint64
		low         bool
	}{
		{50 * gb, 100 * gb, false},
		{4 * gb, 1000 * gb, true}, // menos de 5 GB
		{8 * gb, 100 * gb, true},  // menos del 10 %
		{200 * gb, 1000 * gb, false},
	} {
		if got := lowDisk(c.free, c.total); got != c.low {
			t.Errorf("lowDisk(%d, %d) = %v", c.free/gb, c.total/gb, got)
		}
	}
	if tamano(int64(1536)) != "1,5 KB" && tamano(int64(1536)) != "2 KB" {
		t.Fatalf("tamaño: %s", tamano(int64(1536)))
	}
}

func TestBackups(t *testing.T) {
	e := newEnv(t)
	a, tok := adminClient(e)

	// La copia diaria se hace sola y no se repite el mismo día.
	e.s.autoBackup()
	e.s.autoBackup()
	if n := len(e.s.listBackups()); n != 1 {
		t.Fatalf("copias tras autoBackup: %d", n)
	}
	// A mano, con la hora.
	res, _ := a.PostForm(e.srv.URL+"/admin/copias", url.Values{"csrf": {tok}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("copia a mano: %d", res.StatusCode)
	}
	list := e.s.listBackups()
	if len(list) != 2 {
		t.Fatalf("copias: %d", len(list))
	}
	res, body := e.get(a, "/admin/copias/"+list[0].Name)
	if res.StatusCode != 200 || !strings.HasPrefix(body, "SQLite format 3") {
		t.Fatalf("descarga: %d", res.StatusCode)
	}
	if res, _ := e.get(a, "/admin/copias/..%2Fplataforma.db"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("nombre no válido: %d", res.StatusCode)
	}
	// Solo se guardan las 14 últimas.
	for i := 0; i < 20; i++ {
		os.WriteFile(filepath.Join(e.s.backupDir(), "plataforma-2020-01-"+twoDigits(i+1)+".db"), []byte("x"), 0o600)
	}
	e.s.pruneBackups()
	if n := len(e.s.listBackups()); n != keepBackups {
		t.Fatalf("tras limpiar: %d", n)
	}
	// Un suscriptor no puede descargarlas.
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	if res, _ := e.get(c, "/admin/copias/"+list[0].Name); res.StatusCode == 200 {
		t.Fatal("un suscriptor no debe descargar copias")
	}
	// Ajustes muestra copias y almacenamiento; la actividad lo anota.
	if _, body := e.get(a, "/admin/ajustes"); !strings.Contains(body, "Copias de seguridad") || !strings.Contains(body, "Almacenamiento") {
		t.Fatal("faltan las secciones de Ajustes")
	}
	if _, body := e.get(a, "/admin/actividad"); !strings.Contains(body, "Copia de seguridad hecha a mano") || !strings.Contains(body, "Entró en el panel") {
		t.Fatal("el registro de actividad debería anotar la copia y la entrada")
	}
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + itoa(int64(n))
	}
	return itoa(int64(n))
}

func TestAuditFailedAdminLogin(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	e.login(c, "admin", "mal-mal-mal")
	a, _ := adminClient(e)
	if _, body := e.get(a, "/admin/actividad?tipo=acceso"); !strings.Contains(body, "Contraseña incorrecta") {
		t.Fatal("debería anotar el intento fallido")
	}
}
