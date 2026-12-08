package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const vid = "0123456789abcdef"

func ticketEnv(t *testing.T) (*testEnv, *http.Client) {
	e := newEnv(t)
	e.readyVideo(vid)
	e.st.CreateUser("lucas", "clave-lucas-1", false, e.now.AddDate(0, 1, 0))
	c := e.client()
	e.login(c, "lucas", "clave-lucas-1")
	return e, c
}

func TestMediaNeedsTicket(t *testing.T) {
	e, c := ticketEnv(t)
	tk, _ := e.ticket(c, vid)

	// Con la cookie de la sesión pero sin ticket (lo que haría yt-dlp o ffmpeg): nada.
	for _, p := range []string{"/key/" + vid, "/media/" + vid + "/master.m3u8", "/media/" + vid + "/v0/seg_00000.ts"} {
		if res, _ := e.get(c, p); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s sin ticket: %d, quiero 403", p, res.StatusCode)
		}
	}
	// Con un solo intento sin ticket ya se avisa al administrador.
	u, _ := e.st.GetUserByUsername("lucas")
	if u.Alert != alertNoTicket {
		t.Fatalf("debería quedar avisado de la descarga, aviso: %q", u.Alert)
	}

	// Un ticket inventado o caducado: 412, para que el reproductor recargue la página.
	if res, _ := e.get(c, "/key/"+vid, "X-Play-Ticket", "inventado"); res.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("ticket inventado: %d", res.StatusCode)
	}
	*e.now = e.now.Add(3 * time.Hour) // sin usarlo
	if res, _ := e.get(c, "/key/"+vid, "X-Play-Ticket", tk); res.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("ticket caducado: %d", res.StatusCode)
	}
}

func TestTicketBoundToSessionAndVideo(t *testing.T) {
	e, c := ticketEnv(t)
	tk, _ := e.ticket(c, vid)
	e.readyVideo("fedcba9876543210")
	if res, _ := e.get(c, "/key/fedcba9876543210", "X-Play-Ticket", tk); res.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("el ticket de un vídeo no debe valer para otro: %d", res.StatusCode)
	}
	e.st.CreateUser("otra", "clave-otra-11", false, e.now.AddDate(0, 1, 0))
	o := e.client()
	e.login(o, "otra", "clave-otra-11")
	if res, _ := e.get(o, "/key/"+vid, "X-Play-Ticket", tk); res.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("el ticket de una cuenta no debe valer para otra: %d", res.StatusCode)
	}
}

func TestNoneSiteBlocked(t *testing.T) {
	e, c := ticketEnv(t)
	tk, _ := e.ticket(c, vid)
	for _, p := range []string{"/key/" + vid, "/thumb/" + vid} {
		if res, _ := e.get(c, p, "X-Play-Ticket", tk, "Sec-Fetch-Site", "none", "Sec-Fetch-Dest", "empty"); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s con Sec-Fetch-Site none: %d, quiero 403", p, res.StatusCode)
		}
	}
}

func TestNativePlayerTicketInURL(t *testing.T) {
	e, c := ticketEnv(t)
	tk, _ := e.ticket(c, vid)
	iphone := "Mozilla/5.0 (iPhone; CPU iPhone OS 15_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/15.6 Mobile/15E148 Safari/604.1"
	// Lista con direcciones: el servidor les añade el ticket.
	writeHLS(e, vid, "v0/index.m3u8", "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"/key/"+vid+"\",IV=0x01\n#EXTINF:6.0,\nseg_00000.ts\n#EXT-X-ENDLIST\n")
	res, body := e.get(c, "/media/"+vid+"/v0/index.m3u8?t="+url.QueryEscape(tk), "User-Agent", iphone)
	if res.StatusCode != 200 || !strings.Contains(body, `URI="/key/`+vid+`?t=`+tk+`"`) || !strings.Contains(body, "seg_00000.ts?t="+tk) {
		t.Fatalf("lista para el reproductor nativo: %d\n%s", res.StatusCode, body)
	}
	res, key := e.get(c, "/key/"+vid+"?t="+url.QueryEscape(tk), "User-Agent", iphone)
	v, _ := e.st.GetVideo(vid)
	if res.StatusCode != 200 || key != string(v.Key) {
		t.Fatalf("el reproductor nativo necesita la clave tal cual: %d", res.StatusCode)
	}
	// Un programa que copia la dirección con el ticket no recibe la clave.
	if res, _ := e.get(c, "/key/"+vid+"?t="+url.QueryEscape(tk), "User-Agent", "yt-dlp/2026.01"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("clave sin máscara para otro programa: %d", res.StatusCode)
	}
}

func TestThrottlingFlagsAccount(t *testing.T) {
	e, c := ticketEnv(t)
	tk, _ := e.ticket(c, vid)
	got429 := 0
	for i := 0; i < 100; i++ {
		res, _ := e.get(c, "/media/"+vid+"/v0/seg_00000.ts", "X-Play-Ticket", tk)
		if res.StatusCode == http.StatusTooManyRequests {
			got429++
		}
	}
	if got429 < suspThrottled {
		t.Fatalf("debería haber frenado la descarga: %d frenazos", got429)
	}
	u, _ := e.st.GetUserByUsername("lucas")
	if u.Alert != alertThrottled {
		t.Fatalf("aviso: %q", u.Alert)
	}
}

func TestAdminSeesAndClearsAlert(t *testing.T) {
	e, c := ticketEnv(t)
	e.get(c, "/media/"+vid+"/master.m3u8")
	a := e.client()
	e.login(a, "admin", "admin-secreto-1")
	_, body := e.get(a, "/admin")
	if !strings.Contains(body, "Una cuenta ha intentado") || !strings.Contains(body, alertNoTicket) {
		t.Fatalf("el panel debería avisar del intento de descarga")
	}
	u, _ := e.st.GetUserByUsername("lucas")
	tok := e.csrf(a, "/admin")
	res, _ := a.PostForm(e.srv.URL+"/admin/users/"+itoa(u.ID)+"/alert/clear", url.Values{"csrf": {tok}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("quitar aviso: %d", res.StatusCode)
	}
	u, _ = e.st.GetUserByUsername("lucas")
	if u.Alert != "" {
		t.Fatalf("el aviso debería haberse quitado")
	}
}

func TestRewritePlaylist(t *testing.T) {
	in := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv0/index.m3u8\n\n#EXT-X-KEY:METHOD=AES-128,URI=\"/key/x\",IV=0x1\nseg.ts\r\n"
	out := rewritePlaylist(in, "TK")
	for _, want := range []string{"v0/index.m3u8?t=TK", `URI="/key/x?t=TK",IV=0x1`, "seg.ts?t=TK", "#EXT-X-STREAM-INF:BANDWIDTH=1\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en\n%s", want, out)
		}
	}
}

func writeHLS(e *testEnv, id, file, body string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.worker.HLSDir(id), filepath.FromSlash(file)), []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
}
