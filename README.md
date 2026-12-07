# Plataforma privada de vídeos

Web privada para un solo creador: subes tus vídeos, creas las cuentas de tus suscriptores a mano y les amplías el acceso cuando renuevan. Los vídeos se sirven cifrados y solo se reproducen dentro de la web.

Es un único programa en Go (web, panel y conversión de vídeo) más Caddy para el HTTPS. Todo en Docker.

## Qué incluye

**Para los suscriptores**
- Inicio de sesión con la cuenta que les das.
- Galería de vídeos y reproductor propio (calidad automática o elegida, pantalla completa, atajos de teclado).
- Marca de agua con su usuario y un código de sesión que cambia de posición cada 15 s. Se ve también en pantalla completa.

**Para ti (panel de administración)**
- Crear cuentas con acceso de 1, 3, 6 o 12 meses. La contraseña se genera sola y te aparece lista para copiar y enviar.
- Ampliar el acceso con un clic (+1 mes o +3 meses), o fijar una fecha exacta.
- Desactivar, cerrar la sesión, generar una contraseña nueva o eliminar una cuenta.
- Subir vídeos con barra de progreso. Se convierten solos y ves el porcentaje en vivo.
- Editar el título y la descripción, reintentar una conversión fallida o eliminar vídeos.

**Protección**
- Vídeo en HLS cifrado con AES-128, con una clave distinta por vídeo, guardada en la base de datos y nunca en disco público.
- Cada trozo de vídeo y cada clave se entregan solo si la sesión es válida y la cuenta no ha caducado. Al caducar, el vídeo se corta en el siguiente trozo.
- Una sola sesión por cuenta: si alguien entra desde otro dispositivo, el anterior queda fuera. Así se desaniman las cuentas compartidas.
- No funciona incrustado en otras webs ni enlazado desde fuera.
- Contraseñas con bcrypt, protección CSRF, límite de intentos de inicio de sesión, CSP estricta, cookies `HttpOnly`/`Secure`/`SameSite` y `noindex` para buscadores.

### Lo que no se puede evitar

Ninguna web puede impedir al 100 % que alguien **grabe la pantalla** o, con conocimientos técnicos, extraiga la clave desde su propio navegador mientras tiene la sesión abierta. Por eso existe la marca de agua: si un vídeo se filtra, sabes de qué cuenta salió y puedes desactivarla. En iPhone, la pantalla completa nativa de Safari no muestra la marca de agua (es una limitación de iOS); en el resto de casos se ve siempre.

## Requisitos

- Un servidor con **Docker** y **Docker Compose**.
- Un **dominio** (o subdominio) apuntando a la IP del servidor.
- Los puertos **80 y 443** abiertos hacia el servidor. Si está en casa, redirígelos en el router.
- Espacio en disco: cada hora de vídeo en 1080p ocupa unos 4 GB entre las tres calidades, más el original si lo guardas.

## Instalación

```bash
git clone <URL-de-tu-repo> plataforma
cd plataforma
cp .env.example .env
nano .env        # rellena DOMAIN, SITE_NAME, ADMIN_USER y ADMIN_PASSWORD
docker compose up -d --build
```

Abre `https://tu-dominio` y entra con `ADMIN_USER` y `ADMIN_PASSWORD`. Irás directamente al panel. Después puedes borrar `ADMIN_PASSWORD` del `.env`: solo se usa la primera vez.

Para ver los registros: `docker compose logs -f app`.

### Si ya tienes Nginx, Traefik u otro proxy

No uses el servicio `caddy`. Arranca solo la aplicación (`docker compose up -d --build app`), publica su puerto (por ejemplo `127.0.0.1:8080:8080`) y apunta tu proxy a él. Ten en cuenta:
- Que el proxy **no limite el tamaño** de las subidas (en Nginx: `client_max_body_size 0;` y `proxy_request_buffering off;`).
- Que pase la cabecera `Host` original y `X-Forwarded-For`.
- Mantén `TRUST_PROXY=true` solo si la aplicación no es accesible directamente desde Internet.

## Uso diario

| Quiero… | Dónde |
|---|---|
| Dar de alta a alguien | Panel → **Nueva cuenta** → copia los datos y envíaselos |
| Renovar a alguien que ha pagado | Panel → **+1 mes** en su fila |
| Renovar varios meses o fijar una fecha | Panel → **Más** en su fila |
| Echar a alguien | Panel → **Más** → **Desactivar cuenta** (cierra su sesión al momento) |
| Alguien ha olvidado la contraseña | Panel → **Más** → **Nueva contraseña** |
| Subir un vídeo | Panel → **Subir vídeo** |

Las cuentas que caducan en 7 días o menos aparecen marcadas para que les avises.

## Órdenes útiles

```bash
# Recuperar el acceso de administrador (crea el usuario o le pone una contraseña nueva)
docker compose exec app plataforma reset-admin admin

# Copia de la base de datos (cuentas y claves de los vídeos) con el servidor en marcha
docker compose exec app plataforma backup /data/copia.db
```

## Copias de seguridad

Todo está en el volumen `datos` (`/data` dentro del contenedor):

```
/data/plataforma.db      cuentas, sesiones, vídeos y sus claves de cifrado
/data/videos/<id>/       vídeo convertido (HLS cifrado) y miniatura
/data/originals/         archivos originales (si KEEP_ORIGINALS=true)
```

**Importante:** sin `plataforma.db` los vídeos convertidos no se pueden descifrar. Copia siempre la base de datos junto con los vídeos. Una forma sencilla:

```bash
docker compose exec app plataforma backup /data/copia.db
docker run --rm -v plataforma_datos:/data -v "$PWD":/backup alpine \
  tar czf /backup/copia-$(date +%F).tar.gz -C /data copia.db videos originals
```

(El nombre del volumen puede variar: compruébalo con `docker volume ls`.)

## Actualizar

```bash
git pull
docker compose up -d --build
```

Los datos se conservan en el volumen. Si se estaba convirtiendo un vídeo, la conversión se reanuda al arrancar.

## Configuración (`.env`)

| Variable | Por defecto | Para qué |
|---|---|---|
| `DOMAIN` | — | Dominio de la web (lo usa Caddy para el HTTPS) |
| `SITE_NAME` | `Mi plataforma` | Nombre que aparece en la web |
| `ADMIN_USER` / `ADMIN_PASSWORD` | — | Administrador inicial (solo la primera vez; mínimo 10 caracteres) |
| `TZ` | `Europe/Madrid` | Zona horaria de las fechas |
| `MAX_UPLOAD_GB` | `20` | Tamaño máximo de cada vídeo subido |
| `KEEP_ORIGINALS` | `true` | Guardar el archivo original tras convertirlo |
| `FFMPEG_PRESET` | `veryfast` | Velocidad de conversión (`medium` o `slow` = archivos más pequeños, más lento) |
| `SESSION_DAYS` | `30` | Días de inactividad tras los que se cierra una sesión |
| `COOKIE_SECURE` | `true` | Ponlo a `false` solo para probar en local sin HTTPS |

## Calidades

Cada vídeo se convierte a las calidades que permita el original, sin ampliarlo nunca: 1080p (5 Mbps), 720p (2,8 Mbps) y 480p (1,4 Mbps). Los vídeos verticales se tratan igual, por su lado corto. El reproductor elige la calidad automáticamente según la conexión y el tamaño de la pantalla.

## Desarrollo

Necesitas Go 1.24+ y FFmpeg.

```bash
go test ./...      # incluye una conversión real con FFmpeg
DATA_DIR=./data COOKIE_SECURE=false ADMIN_USER=admin ADMIN_PASSWORD=una-clave-larga go run ./cmd/plataforma
# → http://localhost:8080
```

Estructura:

```
cmd/plataforma/      arranque y órdenes (reset-admin, backup)
internal/config/     configuración desde variables de entorno
internal/store/      base de datos SQLite (cuentas, sesiones, vídeos)
internal/transcode/  conversión a HLS cifrado con FFmpeg (cola, progreso, miniaturas)
internal/server/     web: sesiones, seguridad, galería, reproductor y panel
web/                 plantillas, estilos, scripts y fuentes (incrustados en el ejecutable)
```

## Recordatorio legal

Al vender contenido para adultos eres responsable de verificar que tus suscriptores son mayores de edad, de tener el consentimiento por escrito de cualquier persona que aparezca en tus vídeos y de declarar los ingresos. Revisa la normativa de tu país.

## Licencias de terceros

- [hls.js](https://github.com/video-dev/hls.js), Apache 2.0: `third_party/hls.js-LICENSE.txt`
- [Inter](https://rsms.me/inter/), SIL Open Font License 1.1: `third_party/inter-LICENSE.txt`
