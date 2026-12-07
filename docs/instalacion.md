# Instalación

← [Volver al índice](../README.md)

## Lo que necesitas

- Un servidor o un ordenador siempre encendido con **Docker** y **Docker Compose** (Linux, un NAS, un mini PC…).
- Espacio en disco: cada hora de vídeo en 1080p ocupa unos 4 GB entre las tres calidades, más el archivo original si lo guardas.
- Para que entren desde fuera de tu casa: un dominio o un túnel con **HTTPS** (más abajo).

## Arrancar

```bash
git clone https://github.com/Alexzafra13/videocop.git
cd videocop
docker compose up -d --build
```

Abre **`http://IP-de-tu-servidor:9098`**. La primera vez aparece el asistente:

1. Nombre de la web (lo verán tus suscriptores; se cambia después).
2. Tu usuario y contraseña de administrador (mínimo 10 caracteres).

Hazlo nada más arrancar: hasta que lo completes, cualquiera que abra la web vería el asistente.

Después, entra en **Ajustes** y pon tu número de WhatsApp para que aparezcan los botones de contacto y renovación. Todo lo demás se explica en el [uso diario](administracion.md).

Ver los registros: `docker compose logs -f`.

## Acceso desde Internet con HTTPS

En tu red local funciona tal cual por `http://IP:9098`. Para que tus suscriptores entren desde fuera, **usa siempre HTTPS**: sin él, las contraseñas viajan sin cifrar, el portapapeles no se puede vaciar al hacer capturas y la web no se puede instalar como app.

La aplicación detecta sola si va detrás de un proxy con HTTPS y activa las cookies seguras. No hay que configurar nada en ella.

Opciones, de más fácil a más manual:

- **Cloudflare Tunnel** (recomendado si la tienes en casa): no abre puertos en el router y oculta tu IP. Crea un túnel que apunte a `http://localhost:9098`. En Cloudflare, sube el límite de subida o sube los vídeos desde tu red local, porque el plan gratuito corta las subidas de más de 100 MB.
- **Nginx Proxy Manager, Caddy o Traefik**, si ya usas alguno: crea un proxy de tu dominio a `http://IP:9098` sin límite de tamaño de subida.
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

Con proxy, conviene que el puerto 9098 no quede abierto a Internet directamente: solo el 443 del proxy.

## Copias de seguridad

Todo está en el volumen de Docker `datos` (`/data` dentro del contenedor):

```
/data/plataforma.db      cuentas, sesiones, ajustes, vídeos y sus claves de cifrado
/data/videos/<id>/       vídeo convertido (cifrado) y miniatura
/data/originals/         archivos originales
```

**Importante:** sin `plataforma.db` los vídeos convertidos no se pueden descifrar. Copia siempre la base de datos junto con los vídeos:

```bash
docker compose exec videocop plataforma backup /data/copia.db
docker run --rm -v videocop_datos:/data -v "$PWD":/backup alpine \
  tar czf /backup/copia-$(date +%F).tar.gz -C /data copia.db videos originals
```

El volumen se llama `<carpeta>_datos`; compruébalo con `docker volume ls`. Guarda la copia fuera del servidor.

## Actualizar

```bash
git pull
docker compose up -d --build
```

Los datos se conservan y la base de datos se actualiza sola si hace falta. Si se estaba convirtiendo un vídeo, la conversión se reanuda al arrancar.

## Órdenes útiles

```bash
# Has olvidado tu contraseña de administrador: genera una nueva
docker compose exec videocop plataforma reset-admin TU_USUARIO

# Copia de la base de datos con el servidor en marcha
docker compose exec videocop plataforma backup /data/copia.db
```

## Opciones avanzadas (no hacen falta)

Todo funciona sin configurar nada. Si quieres cambiar algo, añade estas variables en `environment:` dentro de `docker-compose.yml`:

| Variable | Por defecto | Para qué |
|---|---|---|
| `TZ` | `Europe/Madrid` | Zona horaria de las fechas |
| `MAX_UPLOAD_GB` | `20` | Tamaño máximo de cada vídeo subido |
| `KEEP_ORIGINALS` | `true` | Guardar el archivo original tras convertirlo |
| `FFMPEG_PRESET` | `veryfast` | Velocidad de conversión (`medium` o `slow` = archivos más pequeños, más lento) |
| `SESSION_DAYS` | `30` | Días sin entrar tras los que se cierra una sesión |
| `ADMIN_USER` / `ADMIN_PASSWORD` | — | Crear el administrador sin el asistente (instalaciones automatizadas) |
| `COOKIE_SECURE` / `TRUST_PROXY` | automático | Forzar `true`/`false` si la detección automática de HTTPS o del proxy no encaja con tu montaje |

Para cambiar el puerto, edita `ports:` en `docker-compose.yml` (por ejemplo `"8000:9098"`).

## Calidades

Cada vídeo se convierte a las calidades que permita el original, sin ampliarlo nunca: 1080p (5 Mbps), 720p (2,8 Mbps) y 480p (1,4 Mbps). Los vídeos verticales se tratan igual, por su lado corto. El reproductor elige la calidad según la conexión y el tamaño de la pantalla, y cada suscriptor puede fijarla a mano.
