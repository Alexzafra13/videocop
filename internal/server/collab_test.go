package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"plataforma/internal/store"
)

func TestMaskAndShare(t *testing.T) {
	for in, want := range map[string]string{"laura23": "la•••3", "ana": "a•••", "": "•••", "pepe": "pe•••e"} {
		if got := maskName(in); got != want {
			t.Errorf("maskName(%q) = %q, quiero %q", in, got, want)
		}
	}
	if share(999, 50) != 499 || share(1000, 30) != 300 {
		t.Error("reparto")
	}
	if n, ok := parseShare("30 %"); !ok || n != 30 {
		t.Error("parseShare 30 %")
	}
	if _, ok := parseShare("101"); ok {
		t.Error("101 no es válido")
	}
}

func TestCollaboratorFlow(t *testing.T) {
	e := newEnv(t)
	const other = "fedcba9876543210"
	e.readyVideo(vid)
	e.readyVideo(other)
	e.st.UpdateVideoSale(vid, store.AccessBuy, 1000) // 10 €
	a, tok := adminClient(e)

	// El administrador crea al colaborador.
	res, _ := a.PostForm(e.srv.URL+"/admin/colaboradores", url.Values{"csrf": {tok}, "username": {"marta"}, "password": {"clave-marta-1"}})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("crear colaborador: %d", res.StatusCode)
	}
	m, err := e.st.GetUserByUsername("marta")
	if err != nil || !m.IsCollab() || m.PurchaseOnly() {
		t.Fatalf("colaborador: %+v %v", m, err)
	}
	// No sale entre las cuentas de suscriptores; sí en su página.
	if _, body := e.get(a, "/admin"); strings.Contains(body, ">marta") {
		t.Fatal("el colaborador no debería salir en Cuentas")
	}
	if _, body := e.get(a, "/admin/colaboradores"); !strings.Contains(body, "marta") {
		t.Fatal("el colaborador debería salir en Colaboradores")
	}

	// Antes de asignarle el vídeo, no lo puede ver.
	c := e.client()
	if res := e.login(c, "marta", "clave-marta-1"); res.Header.Get("Location") != "/colaborador" {
		t.Fatalf("al entrar debería ir a su panel: %q", res.Header.Get("Location"))
	}
	if _, body := e.get(c, "/v/"+vid); strings.Contains(body, "data-pt=") {
		t.Fatal("sin asignar no debería poder verlo")
	}

	// Se le asigna el vídeo con un 40 % desde la página del vídeo.
	res, _ = a.PostForm(e.srv.URL+"/admin/videos/"+vid, url.Values{"csrf": {tok}, "title": {"Juntos"}, "access": {"buy"}, "price": {"10"},
		"preview_len": {"8"}, "collabs": {"1"}, "collab": {itoa(m.ID)}, "share_" + itoa(m.ID): {"40"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("guardar vídeo: %d", res.StatusCode)
	}
	if !e.st.IsCollaborator(m.ID, vid) {
		t.Fatal("debería ser colaborador del vídeo")
	}
	tk, _ := e.ticket(c, vid)
	if res, _ := e.get(c, "/media/"+vid+"/master.m3u8", "X-Play-Ticket", tk); res.StatusCode != http.StatusOK {
		t.Fatalf("el colaborador debería ver su vídeo: %d", res.StatusCode)
	}
	// Los vídeos de otros creadores ni le aparecen.
	if res, _ := e.get(c, "/v/"+other); res.StatusCode != http.StatusNotFound {
		t.Fatalf("no debería poder abrir vídeos que no son suyos: %d", res.StatusCode)
	}
	if res, _ := e.get(c, "/thumb/"+other, "Sec-Fetch-Site", "same-origin"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("ni su miniatura: %d", res.StatusCode)
	}
	if _, body := e.get(c, "/"); strings.Contains(body, other) || !strings.Contains(body, vid) {
		t.Fatal("la galería solo debería mostrar sus vídeos")
	}

	// Un suscriptor compra el vídeo y otro está suscrito.
	e.st.CreateUser("laura23", "clave-laura-1", false, e.now.AddDate(0, 1, 0))
	buyer, _ := e.st.CreateUser("compradora", "clave-compra-1", false, e.now.AddDate(0, 0, -1).Add(0))
	if err := e.st.AddPurchase(buyer.ID, vid); err != nil {
		t.Fatal(err)
	}
	// El precio cambia después: la venta guarda el de entonces.
	e.st.UpdateVideoSale(vid, store.AccessBuy, 2000)

	_, body := e.get(c, "/colaborador")
	for _, want := range []string{"Juntos", "1 venta", "Total 10 €", "4 €", "la•••3", "co•••a"} {
		if !strings.Contains(body, want) {
			t.Fatalf("el panel del colaborador debería mostrar %q", want)
		}
	}
	if strings.Contains(body, "laura23") || strings.Contains(body, "compradora") {
		t.Fatal("los nombres deberían salir ocultos")
	}

	// Con la opción activada ve los nombres completos.
	res, _ = a.PostForm(e.srv.URL+"/admin/colaboradores/opciones", url.Values{"csrf": {tok}, "names": {"1"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("opciones: %d", res.StatusCode)
	}
	if _, body := e.get(c, "/colaborador"); !strings.Contains(body, "compradora") || !strings.Contains(body, "laura23") {
		t.Fatal("debería ver los nombres completos")
	}

	// Los suscriptores no tienen panel de colaborador ni el colaborador el de admin.
	s := e.client()
	e.login(s, "laura23", "clave-laura-1")
	if res, _ := e.get(s, "/colaborador"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("un suscriptor no debería ver el panel de colaborador: %d", res.StatusCode)
	}
	if res, _ := e.get(c, "/admin/colaboradores"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("el colaborador no debería entrar en el panel de admin: %d", res.StatusCode)
	}

	// Desde su ficha se le quitan los vídeos: deja de verlo al momento.
	res, _ = a.PostForm(e.srv.URL+"/admin/users/"+itoa(m.ID)+"/videos", url.Values{"csrf": {tok}, "video": {other}, "share": {"20"}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/admin/colaboradores?ok=colab-videos" {
		t.Fatalf("vídeos del colaborador: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := e.get(c, "/media/"+vid+"/master.m3u8", "X-Play-Ticket", tk); res.StatusCode != http.StatusForbidden {
		t.Fatalf("sin la colaboración debería cortarse: %d", res.StatusCode)
	}
	shares, _ := e.st.CollabShares(m.ID)
	if len(shares) != 1 || shares[other] != 20 {
		t.Fatalf("colaboraciones: %v", shares)
	}

	// Las acciones sobre el colaborador vuelven a su página.
	res, _ = a.PostForm(e.srv.URL+"/admin/users/"+itoa(m.ID)+"/disable", url.Values{"csrf": {tok}})
	if res.Header.Get("Location") != "/admin/colaboradores?ok=desactivada" {
		t.Fatalf("desactivar: %q", res.Header.Get("Location"))
	}
}

func TestAdminAccount(t *testing.T) {
	e := newEnv(t)
	a, tok := adminClient(e)
	if _, body := e.get(a, "/admin/cuenta"); !strings.Contains(body, "admin") || !strings.Contains(body, "Cambiar la contraseña") {
		t.Fatal("la página de la cuenta debería mostrar el usuario")
	}
	// Con la contraseña actual mal, no cambia nada.
	res, _ := a.PostForm(e.srv.URL+"/admin/cuenta/usuario", url.Values{"csrf": {tok}, "username": {"jefa"}, "current": {"mal"}})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("contraseña actual errónea: %d", res.StatusCode)
	}
	res, _ = a.PostForm(e.srv.URL+"/admin/cuenta/usuario", url.Values{"csrf": {tok}, "username": {"jefa"}, "current": {"admin-secreto-1"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("cambiar usuario: %d", res.StatusCode)
	}
	// Otro dispositivo abierto se cierra al cambiar la contraseña; este sigue dentro.
	other := e.client()
	e.login(other, "jefa", "admin-secreto-1")
	res, _ = a.PostForm(e.srv.URL+"/admin/cuenta/clave", url.Values{"csrf": {tok}, "current": {"admin-secreto-1"},
		"password": {"nueva-clave-123"}, "password2": {"nueva-clave-123"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("cambiar contraseña: %d", res.StatusCode)
	}
	if res, _ := e.get(a, "/admin/cuenta"); res.StatusCode != http.StatusOK {
		t.Fatalf("esta sesión debería seguir abierta: %d", res.StatusCode)
	}
	if res, _ := e.get(other, "/admin"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("la otra sesión debería cerrarse: %d", res.StatusCode)
	}
	if res := e.login(e.client(), "jefa", "nueva-clave-123"); res.Header.Get("Location") != "/admin" {
		t.Fatal("debería entrar con el usuario y la contraseña nuevos")
	}
}

func TestPayouts(t *testing.T) {
	e := newEnv(t)
	e.readyVideo(vid)
	a, tok := adminClient(e)
	a.PostForm(e.srv.URL+"/admin/colaboradores", url.Values{"csrf": {tok}, "username": {"marta.colab"}, "password": {"clave-colab-1"}})
	col, err := e.st.GetUserByUsername("marta.colab")
	if err != nil {
		t.Fatal(err)
	}
	a.PostForm(e.srv.URL+"/admin/videos/"+vid, url.Values{"csrf": {tok}, "title": {"Juntas"}, "access": {"buy"}, "price": {"20"},
		"preview_len": {"8"}, "collabs": {"1"}, "collab": {itoa(col.ID)}, "share_" + itoa(col.ID): {"50"}})
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	buyer, _ := e.st.GetUserByUsername("lucas")
	a.PostForm(e.srv.URL+"/admin/users/"+itoa(buyer.ID)+"/purchases", url.Values{"csrf": {tok}, "video": {vid}})

	// Le corresponden 10 €; se le pagan 4.
	res, _ := a.PostForm(e.srv.URL+"/admin/users/"+itoa(col.ID)+"/payouts", url.Values{"csrf": {tok}, "amount": {"4"}, "note": {"Bizum"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("anotar pago: %d", res.StatusCode)
	}
	_, body := e.get(a, "/admin/colaboradores")
	if !strings.Contains(body, `Pendiente <strong class="money">6 €`) {
		t.Fatal("debería quedar 6 € pendiente")
	}
	// Un suscriptor no puede recibir pagos.
	if res, _ := a.PostForm(e.srv.URL+"/admin/users/"+itoa(buyer.ID)+"/payouts", url.Values{"csrf": {tok}, "amount": {"4"}}); res.StatusCode != http.StatusNotFound {
		t.Fatalf("pago a suscriptor: %d", res.StatusCode)
	}

	c := e.client()
	e.login(c, "marta.colab", "clave-colab-1")
	_, body = e.get(c, "/colaborador")
	if !strings.Contains(body, "Bizum") || !strings.Contains(body, ">6 €<") {
		t.Fatal("el colaborador debería ver su pago y lo pendiente")
	}
	res, csv := e.get(c, "/colaborador/ventas.csv")
	if res.StatusCode != 200 || !strings.Contains(csv, "Juntas") || !strings.Contains(csv, ";10") || strings.Contains(csv, "lucas") {
		t.Fatalf("CSV del colaborador: %q", csv)
	}
	if res, _ := e.get(c, "/admin/users/"+itoa(col.ID)+"/ventas.csv"); res.StatusCode == 200 {
		t.Fatal("el colaborador no debe usar la exportación del administrador")
	}
	if _, csv := e.get(a, "/admin/users/"+itoa(col.ID)+"/ventas.csv"); !strings.Contains(csv, "lucas") {
		t.Fatal("el administrador ve el nombre completo")
	}

	ps, _ := e.st.Payouts(col.ID)
	res, _ = a.PostForm(e.srv.URL+"/admin/payouts/"+itoa(ps[0].ID)+"/delete", url.Values{"csrf": {tok}})
	if ps, _ := e.st.Payouts(col.ID); res.StatusCode != http.StatusSeeOther || len(ps) != 0 {
		t.Fatal("borrar pago")
	}
}
