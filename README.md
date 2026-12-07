# Videocop

Web privada para un solo creador: subes tus vídeos, creas las cuentas de tus suscriptores a mano y les amplías el acceso cuando renuevan. Los vídeos se sirven cifrados y solo se reproducen dentro de la web.

Es un único programa en Go (web, panel y conversión de vídeo) en un solo contenedor de Docker. **Sin archivos de configuración:** se arranca y se configura desde el navegador.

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
- Ajustes: nombre de la web y mensaje de contacto para renovar (por ejemplo, tu Telegram), que aparece en la pantalla de inicio de sesión.

**Protección**
- Vídeo en HLS cifrado con AES-128, con una clave distinta por vídeo, guardada en la base de datos y nunca en disco público.
- Cada trozo de vídeo y cada clave se entregan solo si la sesión es válida y la cuenta no ha caducado. Al caducar, el vídeo se corta en el siguiente trozo.
- Una sola sesión por cuenta: si alguien entra desde otro dispositivo, el anterior queda fuera. Así se desaniman las cuentas compartidas.
- No funciona incrustado en otras webs ni enlazado desde fuera.
- Contraseñas con bcrypt, protección CSRF, límite de intentos de inicio de sesión, CSP estricta, cookies `HttpOnly`/`Secure`/`SameSite` y `noindex` para buscadores.

### Lo que no se puede evitar

Ninguna web puede impedir al 100 % que alguien **grabe la pantalla** o, con conocimientos técnicos, extraiga la clave desde su propio navegador mientras tiene la sesión abierta. Por eso existe la marca de agua: si un vídeo se filtra, sabes de qué cuenta salió y puedes desactivarla. En iPhone, la pantalla completa nativa de Safari no muestra la marca de agua (es una limitación de iOS); en el resto de casos se ve siempre.

## Instalación

Solo necesitas un servidor con **Docker** y **Docker Compose**.

```bash
git clone https://github.com/Alexzafra13/videocop.git
cd videocop
docker compose up -d --build
```

Abre **`http://IP-de-tu-servidor:9098`** en el navegador. La primera vez aparece un asistente: eliges el nombre de la web y creas tu usuario y contraseña de administrador. Hazlo justo después de arrancar: hasta que lo completes, cualquiera que abra la web vería el asistente.

Ya está. Desde el panel creas cuentas y subes vídeos.

Para ver los registros: `docker compose logs -f`.

## Acceso desde Internet y HTTPS

En tu red local funciona tal cual por `http://IP:9098`. Para que tus suscriptores entren desde fuera, **usa HTTPS**: sin él, las contraseñas viajan sin cifrar. La aplicación detecta sola si va detrás de un proxy con HTTPS y activa las cookies seguras; no hay que configurar nada en ella.

Opciones, de más fácil a más manual:

- **Cloudflare Tunnel**: no abre puertos en el router y oculta la IP de tu casa. Crea un túnel que apunte a `http://localhost:9098`.
- **Nginx Proxy Manager, Caddy o Traefik**, si ya usas alguno: crea un proxy de tu dominio a `http://IP:9098`.
- **Nginx a mano**:

  ```nginx
  server {
      server_name videos.tudominio.com;
      client_max_body_size 0;          # sin límite para subir vídeos grandes
      proxy_request_buffering off;
      location / {
          proxy_pass http://127.0.0.1:9098;
          proxy_set_header Host $host;
          proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
          proxy_set_header X-Forwarded-Proto $scheme;
      }
      # + tu certificado (certbot --nginx)
  }
  ```

Con proxy, el proxy no debe limitar el tamaño de las subidas, y conviene que el puerto 9098 no quede abierto a Internet directamente (solo el 443 del proxy).

## Uso diario

| Quiero… | Dónde |
|---|---|
| Dar de alta a alguien | Panel → **Nueva cuenta** → copia los datos y envíaselos |
| Renovar a alguien que ha pagado | Panel → **+1 mes** en su fila |
| Renovar varios meses o fijar una fecha | Panel → **Más** en su fila |
| Echar a alguien | Panel → **Más** → **Desactivar cuenta** (cierra su sesión al momento) |
| Alguien ha olvidado la contraseña | Panel → **Más** → **Nueva contraseña** |
| Subir un vídeo | Panel → **Subir vídeo** |
| Cambiar el nombre o el mensaje de contacto | Panel → **Ajustes** |

Las cuentas que caducan en 7 días o menos aparecen marcadas para que les avises.

## Órdenes útiles

```bash
# Has olvidado tu contraseña de administrador: genera una nueva
docker compose exec videocop plataforma reset-admin TU_USUARIO

# Copia de la base de datos (cuentas y claves de los vídeos) con el servidor en marcha
docker compose exec videocop plataforma backup /data/copia.db
```

## Copias de seguridad

Todo está en el volumen de Docker `datos` (`/data` dentro del contenedor):

```
/data/plataforma.db      cuentas, sesiones, ajustes, vídeos y sus claves de cifrado
/data/videos/<id>/       vídeo convertido (HLS cifrado) y miniatura
/data/originals/         archivos originales
```

**Importante:** sin `plataforma.db` los vídeos convertidos no se pueden descifrar. Copia siempre la base de datos junto con los vídeos:

```bash
docker compose exec videocop plataforma backup /data/copia.db
docker run --rm -v videocop_datos:/data -v "$PWD":/backup alpine \
  tar czf /backup/copia-$(date +%F).tar.gz -C /data copia.db videos originals
```

(El volumen se llama `<carpeta>_datos`; compruébalo con `docker volume ls`.)

Espacio orientativo: cada hora de vídeo en 1080p ocupa unos 4 GB entre las tres calidades, más el original.

## Actualizar

```bash
git pull
docker compose up -d --build
```

Los datos se conservan. Si se estaba convirtiendo un vídeo, la conversión se reanuda al arrancar.

## Opciones avanzadas (no hacen falta)

Todo funciona sin configurar nada. Si quieres cambiar algo, añade estas variables en `environment:` dentro de `docker-compose.yml`:

| Variable | Por defecto | Para qué |
|---|---|---|
| `TZ` | `Europe/Madrid` | Zona horaria de las fechas |
| `MAX_UPLOAD_GB` | `20` | Tamaño máximo de cada vídeo subido |
| `KEEP_ORIGINALS` | `true` | Guardar el archivo original tras convertirlo |
| `FFMPEG_PRESET` | `veryfast` | Velocidad de conversión (`medium` o `slow` = archivos más pequeños, más lento) |
| `SESSION_DAYS` | `30` | Días de inactividad tras los que se cierra una sesión |
| `ADMIN_USER` / `ADMIN_PASSWORD` | — | Crear el administrador sin el asistente (instalaciones automatizadas) |
| `COOKIE_SECURE` / `TRUST_PROXY` | automático | Forzar `true`/`false` si la detección automática de HTTPS o del proxy no encaja con tu montaje |

Para cambiar el puerto, edita `ports:` en `docker-compose.yml` (por ejemplo `"8000:9098"`).

## Calidades

Cada vídeo se convierte a las calidades que permita el original, sin ampliarlo nunca: 1080p (5 Mbps), 720p (2,8 Mbps) y 480p (1,4 Mbps). Los vídeos verticales se tratan igual, por su lado corto. El reproductor elige la calidad automáticamente según la conexión y el tamaño de la pantalla.

## Desarrollo

Necesitas Go 1.24+ y FFmpeg.

```bash
go test ./...      # incluye una conversión real con FFmpeg
DATA_DIR=./data go run ./cmd/plataforma
# → http://localhost:9098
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
