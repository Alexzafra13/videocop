package server

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// Aviso de mayoría de edad y textos legales.
//
// Antes de la pantalla de entrada se pide confirmar que se es mayor de 18 años y
// que se aceptan las condiciones (se recuerda un año en una cookie). Las
// condiciones de uso y la política de privacidad se pueden editar en Ajustes;
// mientras no se escriban, se muestra una plantilla con el nombre de la web.

const ageCookie = "mayor"

func (s *Server) ageConfirmed(r *http.Request) bool {
	c, err := r.Cookie(ageCookie)
	return err == nil && c.Value == "1"
}

// rememberAge guarda (o renueva) la confirmación durante un año: mientras se
// siga usando la web en ese dispositivo, no vuelve a preguntarse.
func (s *Server) rememberAge(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: ageCookie, Value: "1", Path: "/", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, Secure: s.secureCookies(r), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) handleAgeConfirm(w http.ResponseWriter, r *http.Request) {
	s.rememberAge(w, r)
	redirect(w, r, "/login")
}

type legalDoc struct {
	Key   string // ajuste donde se guarda
	Slug  string
	Title string
	def   func(s *Server) string
}

var legalDocs = []legalDoc{
	{Key: "legal_terms", Slug: "condiciones", Title: "Condiciones de uso", def: defaultTerms},
	{Key: "legal_privacy", Slug: "privacidad", Title: "Política de privacidad", def: defaultPrivacy},
}

func (s *Server) legalText(d legalDoc) (text string, custom bool) {
	if t := s.store.GetSetting(d.Key, ""); t != "" {
		return t, true
	}
	return d.def(s), false
}

func (s *Server) handleLegal(w http.ResponseWriter, r *http.Request) {
	for _, d := range legalDocs {
		if d.Slug == r.PathValue("doc") {
			text, _ := s.legalText(d)
			s.render(w, r, "legal.html", http.StatusOK, map[string]any{"Heading": d.Title, "Text": text})
			return
		}
	}
	s.notFound(w, r)
}

// saveLegal guarda los textos de Ajustes. Vacío o igual a la plantilla = plantilla.
func (s *Server) saveLegal(r *http.Request) (string, error) {
	for _, d := range legalDocs {
		t := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue(d.Key), "\r\n", "\n"))
		if utf8.RuneCountInString(t) > 30000 {
			return d.Title + " admite hasta 30.000 caracteres.", nil
		}
		if t == strings.TrimSpace(d.def(s)) {
			t = ""
		}
		if err := s.store.SetSetting(d.Key, t); err != nil {
			return "", err
		}
	}
	return "", nil
}

func (s *Server) legalValues() map[string]string {
	out := map[string]string{}
	for _, d := range legalDocs {
		out[d.Key], _ = s.legalText(d)
	}
	return out
}

func defaultTerms(s *Server) string {
	site := s.site()
	return `CONDICIONES DE USO DE ` + strings.ToUpper(site) + `

1. Contenido para adultos
Esta web contiene material de carácter sexual explícito dirigido exclusivamente a personas mayores de 18 años (o de la mayoría de edad legal de su país, si es superior). Al entrar declaras que la tienes y que ver este contenido es legal donde te encuentras.

2. Cuenta personal
Tu cuenta es personal e intransferible. Solo se permite una sesión activa a la vez. No compartas tu usuario ni tu contraseña.

3. Uso del contenido
Todo el contenido está protegido por derechos de autor y de imagen. Solo puedes verlo dentro de esta web para uso personal. Está prohibido descargarlo, grabarlo, hacer capturas, copiarlo, compartirlo o publicarlo en cualquier otro sitio. Cada vídeo lleva una marca de agua que identifica la cuenta que lo reproduce.

4. Suscripción y compras
La suscripción da acceso al contenido incluido durante el periodo contratado. Las compras individuales dan acceso permanente al contenido comprado mientras la web siga activa. Los pagos se acuerdan directamente con nosotros.

5. Suspensión de la cuenta
Podemos suspender o cancelar sin reembolso las cuentas que incumplan estas condiciones, en especial si se intenta descargar o difundir el contenido. La difusión no autorizada puede dar lugar a acciones legales.

6. Personas que aparecen en el contenido
Todas las personas que aparecen en el contenido eran mayores de edad en el momento de la grabación y han dado su consentimiento para su grabación y publicación.

7. Contacto
Para cualquier duda, solicitud o reclamación, escríbenos por WhatsApp o por el medio de contacto que te hayamos facilitado.`
}

func defaultPrivacy(s *Server) string {
	site := s.site()
	return `POLÍTICA DE PRIVACIDAD DE ` + strings.ToUpper(site) + `

Responsable
El responsable de tus datos es el titular de ` + site + `. Puedes contactar con nosotros por WhatsApp o por el medio de contacto que te hayamos facilitado.

Qué datos guardamos
- Tu nombre de usuario y tu contraseña (guardada cifrada, nadie puede leerla).
- Tu número de WhatsApp, si nos lo das.
- Las fechas de tu suscripción y los vídeos que has comprado.
- Datos técnicos de la sesión: dirección IP, tipo de navegador y fecha de último acceso.

Para qué los usamos
Para darte acceso a tu cuenta, gestionar tu suscripción y tus compras, avisarte de renovaciones, proteger el contenido (marca de agua y detección de descargas) y evitar el uso indebido de las cuentas.

Base legal
La ejecución del servicio que has contratado y nuestro interés legítimo en proteger el contenido y la web.

Con quién los compartimos
Con nadie, salvo obligación legal. Las personas que colaboran en el contenido pueden ver, como mucho, tu nombre de usuario (o parte de él) y la fecha de tus compras de sus vídeos; nunca tu teléfono.

Cuánto tiempo
Mientras tengas la cuenta. Si la eliminamos, se borran tus datos. Las sesiones caducan solas.

Cookies
Usamos solo las cookies necesarias para mantener tu sesión iniciada y recordar que has confirmado tu mayoría de edad. No usamos cookies de publicidad ni de análisis.

Tus derechos
Puedes pedirnos acceder a tus datos, corregirlos o borrarlos, oponerte a su uso o limitarlo, y llevártelos. Si crees que no los tratamos bien, puedes reclamar ante la Agencia Española de Protección de Datos (www.aepd.es).`
}
