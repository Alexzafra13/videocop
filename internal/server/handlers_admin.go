package server

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"plataforma/internal/store"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)

// Mensajes tras una acción (se pasan por código para no reflejar texto arbitrario).
var notices = map[string]string{
	"ampliada":       "Acceso ampliado.",
	"ampliada-cobro": "Acceso ampliado y cobro anotado en Ingresos.",
	"fecha":          "Fecha de acceso actualizada.",
	"desactivada":    "Cuenta desactivada y sesión cerrada.",
	"activada":       "Cuenta activada.",
	"sesion":         "Sesión cerrada.",
	"eliminada":      "Cuenta eliminada.",
	"subido":         "Vídeo subido. Se está convirtiendo; aparecerá en la web cuando termine.",
	"guardado":       "Vídeo guardado.",
	"reintentando":   "Vídeo en cola de nuevo.",
	"video-borrado":  "Vídeo eliminado.",
	"whatsapp":       "WhatsApp guardado.",
	"aviso":          "Aviso quitado.",
	"compra":         "Compra añadida: ya puede ver el vídeo.",
	"compra-quitada": "Compra retirada.",
	"pago":           "Pago al colaborador anotado.",
	"pago-borrado":   "Pago al colaborador eliminado.",
	"opciones":       "Opciones guardadas.",
	"colab-videos":   "Vídeos del colaborador guardados.",
}

var editNotices = map[string]string{
	"doc":         "Documento guardado.",
	"doc-borrado": "Documento eliminado.",
}

type subscriberRow struct {
	*store.User
	Expired   bool
	DaysLeft  int
	Soon      bool
	Remind    string         // enlace de WhatsApp para avisarle de que caduca o ha caducado
	Purchases []*store.Video // vídeos comprados
	CanBuy    []*store.Video // vídeos a la venta que aún no tiene
}

func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListSubscribers()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	videos, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	bought, err := s.store.PurchasesByUser()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	byID := map[string]*store.Video{}
	var forSale []*store.Video
	for _, v := range videos {
		byID[v.ID] = v
		if v.Ready() && v.ForSale() {
			forSale = append(forSale, v)
		}
	}
	now := s.store.Now()
	rows := make([]subscriberRow, 0, len(users))
	active, expired, disabled, soon, alerts, buyers := 0, 0, 0, 0, 0, 0
	for _, u := range users {
		row := subscriberRow{User: u}
		if u.Alert != "" {
			alerts++
		}
		has := map[string]bool{}
		for _, id := range bought[u.ID] {
			if v := byID[id]; v != nil {
				row.Purchases = append(row.Purchases, v)
				has[id] = true
			}
		}
		for _, v := range forSale {
			if !has[v.ID] {
				row.CanBuy = append(row.CanBuy, v)
			}
		}
		switch {
		case u.Disabled:
			disabled++
		case u.PurchaseOnly():
			buyers++
		case !now.Before(u.ExpiresAt):
			row.Expired = true
			expired++
		default:
			active++
			row.DaysLeft = int(u.ExpiresAt.Sub(now).Hours()/24) + 1
			row.Soon = row.DaysLeft <= 7
			if row.Soon {
				soon++
			}
		}
		if !u.Disabled && (row.Soon || row.Expired) {
			row.Remind = s.reminderLink(u, now)
		}
		rows = append(rows, row)
	}
	summary := plural(active, "activa", "activas") + " · " + plural(expired, "caducada", "caducadas")
	if buyers > 0 {
		summary += " · " + plural(buyers, "solo compras", "solo compras")
	}
	if disabled > 0 {
		summary += " · " + plural(disabled, "desactivada", "desactivadas")
	}
	docCounts, err := s.store.ConsentCounts()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	views, err := s.viewStats()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	monthIncome, err := s.monthIncome()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	report, err := s.lastMonthReport()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "admin.html", http.StatusOK, map[string]any{
		"Report":          report,
		"DocCounts":       docCounts,
		"Views":           views,
		"MonthIncome":     monthIncome,
		"Usage":           s.diskUsage(videos, false),
		"Now":             s.store.Now(),
		"MonthName":       mesesLargos[s.store.Now().In(s.cfg.Location).Month()-1],
		"Prices":          s.planPrices(),
		"Subscribers":     rows,
		"Summary":         summary,
		"Active":          active,
		"ExpiredCount":    expired,
		"SoonCount":       soon,
		"DisabledCount":   disabled,
		"AlertCount":      alerts,
		"ForSale":         len(forSale),
		"Videos":          videos,
		"Notice":          notices[r.URL.Query().Get("ok")],
		"Renewed":         s.renewedNotice(r),
		"SuggestPassword": generatePassword(),
		"MaxUploadGB":     float64(s.cfg.MaxUploadSize) / (1 << 30),
	})
}

func (s *Server) userFromPath(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	u, err := s.store.GetUser(id)
	if err != nil || u.IsAdmin {
		s.notFound(w, r)
		return nil, false
	}
	return u, true
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := strings.TrimSpace(r.PostFormValue("password"))
	months, _ := strconv.Atoi(r.PostFormValue("months"))
	phone, phoneOK := normalizePhone(r.PostFormValue("phone"))

	var problem string
	switch {
	case !phoneOK:
		problem = "El WhatsApp no es válido. Escríbelo con el prefijo del país, por ejemplo +34 600 123 456, o déjalo vacío."
	case !usernameRe.MatchString(username):
		problem = "El usuario debe tener entre 3 y 32 caracteres: letras, números, punto, guion o guion bajo."
	case utf8.RuneCountInString(password) < 8:
		problem = "La contraseña debe tener al menos 8 caracteres."
	case months < 0 || months > 24:
		problem = "Elige una duración válida."
	}
	charged, chargedOK := s.chargedAmount(r, months)
	if problem == "" && months > 0 && !chargedOK {
		problem = "El importe cobrado no es válido. Escríbelo como 19,99, o déjalo vacío para usar el precio de la tarifa."
	}
	if problem == "" {
		var expires time.Time // 0 meses: cuenta de solo compras, sin suscripción
		if months > 0 {
			expires = s.store.Now().AddDate(0, months, 0)
		}
		u, err := s.store.CreateUser(username, password, false, expires)
		if errors.Is(err, store.ErrUsernameTaken) {
			problem = "Ya existe una cuenta con ese usuario."
		} else if err != nil {
			s.serverError(w, r, err)
			return
		} else {
			if phone != "" {
				if err := s.store.SetPhone(u.ID, phone); err != nil {
					s.serverError(w, r, err)
					return
				}
				u.Phone = phone
			}
			if months > 0 && charged > 0 {
				if err := s.store.AddPayment(u.ID, u.Username, months, charged, ""); err != nil {
					s.serverError(w, r, err)
					return
				}
			}
			s.audit(r, "cuenta", "Creó la cuenta · "+u.Username)
			s.renderCredentials(w, r, "Cuenta creada", u, password)
			return
		}
	}
	s.renderError(w, r, http.StatusBadRequest, problem)
}

func (s *Server) renderCredentials(w http.ResponseWriter, r *http.Request, title string, u *store.User, password string) {
	loginURL := s.baseURL(r) + "/login"
	s.render(w, r, "credentials.html", http.StatusOK, map[string]any{
		"Heading":    title,
		"Account":    u,
		"Password":   password,
		"LoginURL":   loginURL,
		"SendLink":   s.credentialsLink(u, password, loginURL),
		"PhoneLabel": prettyPhone(u.Phone),
	})
}

// handleClearAlert quita el aviso de actividad sospechosa de una cuenta.
func (s *Server) handleClearAlert(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.ClearAlert(u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.store.ClearLogins(u.ID) // empieza de cero la cuenta de sitios
	s.userDone(w, r, u, "aviso")
}

func (s *Server) handleSetPhone(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	phone, valid := normalizePhone(r.PostFormValue("phone"))
	if !valid {
		s.renderError(w, r, http.StatusBadRequest, "El WhatsApp no es válido. Escríbelo con el prefijo del país, por ejemplo +34 600 123 456, o déjalo vacío para quitarlo.")
		return
	}
	if err := s.store.SetPhone(u.ID, phone); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "whatsapp")
}

func (s *Server) handleExtendUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	months, _ := strconv.Atoi(r.PostFormValue("months"))
	if months < 1 || months > 24 {
		months = 1
	}
	charged, ok := s.chargedAmount(r, months)
	if !ok {
		s.renderError(w, r, http.StatusBadRequest, "El importe cobrado no es válido. Escríbelo como 19,99, o déjalo vacío para usar el precio de la tarifa.")
		return
	}
	if _, err := s.store.ExtendUser(u.ID, months); err != nil {
		s.serverError(w, r, err)
		return
	}
	if charged > 0 {
		if err := s.store.AddPayment(u.ID, u.Username, months, charged, ""); err != nil {
			s.serverError(w, r, err)
			return
		}
		s.renewDone(w, r, u, "ampliada-cobro")
		return
	}
	s.renewDone(w, r, u, "ampliada")
}

func (s *Server) handleSetExpiry(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	d, err := time.ParseInLocation("2006-01-02", r.PostFormValue("date"), s.cfg.Location)
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Fecha no válida.")
		return
	}
	// El acceso dura hasta el final del día elegido (23:59:59).
	if err := s.store.SetExpiry(u.ID, d.AddDate(0, 0, 1).Add(-time.Second)); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "fecha")
}

func (s *Server) handleDisableUser(disabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.userFromPath(w, r)
		if !ok {
			return
		}
		if err := s.store.SetDisabled(u.ID, disabled); err != nil {
			s.serverError(w, r, err)
			return
		}
		if disabled {
			s.userDone(w, r, u, "desactivada")
			return
		}
		// Al reactivarla se empieza de cero la cuenta de sitios desde los que ha entrado.
		s.store.ClearLogins(u.ID)
		if strings.Contains(u.Alert, "cuenta compartida") {
			s.store.ClearAlert(u.ID)
		}
		s.userDone(w, r, u, "activada")
	}
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	pw := generatePassword()
	if err := s.store.SetPassword(u.ID, pw); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.audit(r, "cuenta", "Generó una contraseña nueva · "+u.Username)
	s.renderCredentials(w, r, "Contraseña nueva", u, pw)
}

func (s *Server) handleLogoutUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteUserSessions(u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "sesion")
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteUser(u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "eliminada")
}

// ---------- vídeos ----------

// handleUpload recibe el vídeo en streaming (sin cargarlo en memoria) y lo pone en cola.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	isFetch := r.Header.Get("X-Requested-With") == "fetch"
	fail := func(status int, msg string) {
		if isFetch {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]string{"error": msg})
			return
		}
		s.renderError(w, r, status, msg)
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadSize+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		fail(http.StatusBadRequest, "Formulario no válido.")
		return
	}
	csrfOK := validCSRF(sess, r.Header.Get("X-CSRF-Token"))
	id := store.RandomHex(8)
	partPath := s.worker.UploadPath(id) + ".part"
	defer os.Remove(partPath) // por si algo falla a medias

	var title, description, sourceName string
	gotFile := false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(http.StatusBadRequest, uploadErr(err))
			return
		}
		switch part.FormName() {
		case "csrf":
			v, _ := io.ReadAll(io.LimitReader(part, 200))
			csrfOK = csrfOK || validCSRF(sess, string(v))
		case "title":
			v, _ := io.ReadAll(io.LimitReader(part, 1000))
			title = strings.TrimSpace(string(v))
		case "description":
			v, _ := io.ReadAll(io.LimitReader(part, 10000))
			description = strings.TrimSpace(string(v))
		case "file":
			if !csrfOK {
				fail(http.StatusForbidden, "La página ha caducado. Recarga e inténtalo de nuevo.")
				return
			}
			if part.FileName() == "" || gotFile {
				io.Copy(io.Discard, part)
				continue
			}
			sourceName = filepath.Base(part.FileName())
			f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			_, err = io.CopyBuffer(f, part, make([]byte, 1<<20))
			cerr := f.Close()
			if err != nil {
				fail(http.StatusBadRequest, uploadErr(err))
				return
			}
			if cerr != nil {
				s.serverError(w, r, cerr)
				return
			}
			gotFile = true
		default:
			io.Copy(io.Discard, part)
		}
		part.Close()
	}
	if !csrfOK {
		fail(http.StatusForbidden, "La página ha caducado. Recarga e inténtalo de nuevo.")
		return
	}
	if !gotFile {
		fail(http.StatusBadRequest, "Selecciona un archivo de vídeo.")
		return
	}
	if title == "" {
		title = strings.TrimSuffix(sourceName, filepath.Ext(sourceName))
	}
	if utf8.RuneCountInString(title) > 200 {
		title = string([]rune(title)[:200])
	}
	if err := os.Rename(partPath, s.worker.UploadPath(id)); err != nil {
		s.serverError(w, r, err)
		return
	}
	if _, err := s.store.CreateVideo(id, title, description, sourceName); err != nil {
		os.Remove(s.worker.UploadPath(id))
		s.serverError(w, r, err)
		return
	}
	s.worker.Enqueue(id)
	s.log.Info("vídeo subido", "id", id, "archivo", sourceName)
	if isFetch {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id": id, "redirect": "/admin?ok=subido#videos"})
		return
	}
	s.audit(r, "video", "Subió el vídeo «"+title+"»")
	redirect(w, r, "/admin?ok=subido#videos")
}

func uploadErr(err error) string {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return "El archivo supera el tamaño máximo permitido."
	}
	return "La subida se ha interrumpido. Inténtalo de nuevo."
}

func (s *Server) videoFromPath(w http.ResponseWriter, r *http.Request) (*store.Video, bool) {
	id := r.PathValue("id")
	if !videoIDRe.MatchString(id) {
		s.notFound(w, r)
		return nil, false
	}
	v, err := s.store.GetVideo(id)
	if err != nil {
		s.notFound(w, r)
		return nil, false
	}
	return v, true
}

func (s *Server) handleEditVideoPage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	collabs, err := s.store.ListCollaborators()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	current, err := s.store.VideoCollaborators()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	shares := map[int64]int{}
	for _, c := range current[v.ID] {
		shares[c.UserID] = c.Share
	}
	type opt struct {
		*store.User
		On    bool
		Share int
	}
	opts := make([]opt, 0, len(collabs))
	for _, c := range collabs {
		pct, on := shares[c.ID]
		opts = append(opts, opt{User: c, On: on, Share: pct})
	}
	docs, err := s.store.ListConsents(v.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	all, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var photos []store.Photo
	if v.IsAlbum() {
		if photos, err = s.store.Photos(v.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	notice := editNotices[r.URL.Query().Get("ok")]
	if notice == "" {
		notice = albumNotices[r.URL.Query().Get("ok")]
	}
	s.render(w, r, "video_edit.html", http.StatusOK, map[string]any{
		"Video": v, "Collabs": opts, "AllTags": popularTags(all, 0), "TagList": strings.Join(v.Tags, ", "),
		"Scheduled":    v.PublishAt.After(s.store.Now()),
		"PublishValue": v.PublishAt.In(s.cfg.Location).Format("2006-01-02T15:04"), "Consents": docs, "ConsentKinds": consentKinds,
		"Notice": notice, "Photos": photos,
	})
}

func (s *Server) handleEditVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	title := strings.TrimSpace(r.PostFormValue("title"))
	description := strings.TrimSpace(r.PostFormValue("description"))
	if title == "" || utf8.RuneCountInString(title) > 200 || utf8.RuneCountInString(description) > 5000 {
		s.renderError(w, r, http.StatusBadRequest, "El título es obligatorio (máx. 200 caracteres) y la descripción admite hasta 5000.")
		return
	}
	access := r.PostFormValue("access")
	if !store.ValidAccess(access) {
		access = store.AccessSub
	}
	price := v.PriceCents
	if access != store.AccessSub {
		var ok bool
		if price, ok = parsePrice(r.PostFormValue("price")); !ok {
			s.renderError(w, r, http.StatusBadRequest, "Para venderlo suelto, escribe un precio válido, por ejemplo 9,99.")
			return
		}
	}
	plen, _ := strconv.ParseFloat(r.PostFormValue("preview_len"), 64)
	if plen < 0 || plen > 60 {
		plen = 8
	}
	pstart := -1.0
	if in := strings.TrimSpace(r.PostFormValue("preview_start")); in != "" {
		sec, ok := parseClock(in)
		if !ok {
			s.renderError(w, r, http.StatusBadRequest, "El inicio de la vista previa no es válido. Escríbelo como minutos:segundos, por ejemplo 1:30, o déjalo vacío para elegirlo solo.")
			return
		}
		pstart = sec
	}
	// Publicación programada (vacío = publicarlo ya).
	var publishAt time.Time
	if in := strings.TrimSpace(r.PostFormValue("publish_at")); in != "" {
		t, err := time.ParseInLocation("2006-01-02T15:04", in, s.cfg.Location)
		if err != nil {
			s.renderError(w, r, http.StatusBadRequest, "La fecha de publicación no es válida.")
			return
		}
		if t.After(s.store.Now()) {
			publishAt = t
		}
	}
	// Colaboradores marcados, cada uno con su porcentaje de las ventas.
	var collabShares map[int64]int
	if r.PostFormValue("collabs") == "1" {
		collabShares = map[int64]int{}
		for _, raw := range r.PostForm["collab"] {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				continue
			}
			pct, ok := parseShare(r.PostFormValue("share_" + raw))
			if !ok {
				s.renderError(w, r, http.StatusBadRequest, "El porcentaje de cada colaborador debe ser un número entre 0 y 100.")
				return
			}
			collabShares[id] = pct
		}
	}
	if err := s.store.UpdateVideoMeta(v.ID, title, description); err != nil {
		s.serverError(w, r, err)
		return
	}
	if !publishAt.Equal(v.PublishAt) && !(publishAt.IsZero() && !v.PublishAt.After(s.store.Now())) {
		if err := s.store.SetPublishAt(v.ID, publishAt); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	if err := s.store.SetVideoTags(v.ID, parseTags(r.PostFormValue("tags"))); err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.store.UpdateVideoSale(v.ID, access, price); err != nil {
		s.serverError(w, r, err)
		return
	}
	if collabShares != nil {
		if err := s.store.SetVideoCollaborators(v.ID, collabShares); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	s.audit(r, "video", "Editó «"+title+"»")
	if v.IsAlbum() {
		redirect(w, r, "/admin?ok=guardado#videos")
		return
	}
	if pstart != v.PreviewStart || plen != v.PreviewLen || (!v.PreviewReady && plen > 0) {
		if err := s.store.SetPreview(v.ID, pstart, plen); err != nil {
			s.serverError(w, r, err)
			return
		}
		if v.Ready() {
			s.worker.RequestPreview(v.ID)
		}
	}

	redirect(w, r, "/admin?ok=guardado#videos")
}

func (s *Server) handleRetryVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	if v.Status != store.StatusFailed {
		redirect(w, r, "/admin#videos")
		return
	}
	if _, err := os.Stat(s.worker.UploadPath(v.ID)); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "El archivo original ya no está. Elimina el vídeo y súbelo de nuevo.")
		return
	}
	if err := s.store.SetVideoProcessing(v.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.worker.Enqueue(v.ID)
	redirect(w, r, "/admin?ok=reintentando#videos")
}

func (s *Server) handleDeleteVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.videoFromPath(w, r)
	if !ok {
		return
	}
	docs := s.store.ConsentFiles(v.ID)
	if err := s.store.DeleteVideo(v.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.worker.Remove(v.ID, v.SourceName)
	s.removeConsentFiles(docs)
	forgetUsage()
	s.audit(r, "video", "Borró «"+v.Title+"»")
	redirect(w, r, "/admin?ok=video-borrado#videos")
}

// handleVideoStatus devuelve el estado de los vídeos para actualizar el progreso en el panel.
func (s *Server) handleVideoStatus(w http.ResponseWriter, r *http.Request) {
	videos, err := s.store.ListVideos(false, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	type item struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Progress int    `json:"progress"`
	}
	out := make([]item, 0, len(videos))
	for _, v := range videos {
		out = append(out, item{v.ID, v.Status, v.Progress})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}

func randomBytes(n int) []byte {
	// Muestreo por rechazo para que todos los caracteres sean igual de probables.
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			panic(err)
		}
		for _, b := range buf {
			if b < 220 && len(out) < n { // 220 = 4 × 55, múltiplo del alfabeto
				out = append(out, b)
			}
		}
	}
	return out
}

// parseClock lee «1:30», «01:02:03» o «90» como segundos.
func parseClock(in string) (float64, bool) {
	parts := strings.Split(in, ":")
	if len(parts) > 3 {
		return 0, false
	}
	total := 0.0
	for i, p := range parts {
		n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(p), ",", "."), 64)
		if err != nil || n < 0 || (i > 0 && n >= 60) {
			return 0, false
		}
		total = total*60 + n
	}
	return total, true
}

// handleAddPurchase da a una cuenta acceso a un vídeo comprado.
func (s *Server) handleAddPurchase(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	v, err := s.store.GetVideo(r.PostFormValue("video"))
	if err != nil || !v.ForSale() {
		s.renderError(w, r, http.StatusBadRequest, "Elige un vídeo que esté a la venta.")
		return
	}
	if err := s.store.AddPurchase(u.ID, v.ID); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "compra")
}

// handleRemovePurchase retira el acceso a un vídeo comprado.
func (s *Server) handleRemovePurchase(w http.ResponseWriter, r *http.Request) {
	u, ok := s.userFromPath(w, r)
	if !ok {
		return
	}
	if err := s.store.RemovePurchase(u.ID, r.PostFormValue("video")); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.userDone(w, r, u, "compra-quitada")
}

// renewDone: tras renovar, vuelve al panel con un botón para confirmárselo por WhatsApp.
func (s *Server) renewDone(w http.ResponseWriter, r *http.Request, u *store.User, code string) {
	if u.IsCollab() {
		s.userDone(w, r, u, code)
		return
	}
	s.audit(r, "cuenta", userAuditText[code]+" · "+u.Username)
	redirect(w, r, "/admin?ok="+code+"&u="+strconv.FormatInt(u.ID, 10)+"#cuentas")
}

type renewedView struct {
	Username string
	Link     string
}

// renewedNotice: la cuenta recién renovada (para el botón de confirmación), si la hay.
func (s *Server) renewedNotice(r *http.Request) *renewedView {
	q := r.URL.Query()
	if !strings.HasPrefix(q.Get("ok"), "ampliada") {
		return nil
	}
	id, err := strconv.ParseInt(q.Get("u"), 10, 64)
	if err != nil {
		return nil
	}
	u, err := s.store.GetUser(id)
	if err != nil {
		return nil
	}
	return &renewedView{Username: u.Username, Link: s.renewedLink(u)}
}
