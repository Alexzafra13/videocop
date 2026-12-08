# Instalación

← [Volver al índice](../README.md)

## Lo que necesitas

- Un servidor con **Docker** y **Docker Compose**: un VPS (Hetzner, OVH, Contabo…), un mini PC o un NAS. 2 núcleos y 2 GB de RAM bastan; más núcleos = conversiones más rápidas.
- Espacio en disco: cada hora de vídeo en 1080p ocupa unos 4 GB entre las tres calidades, más el original si lo guardas.
- Un **dominio** (por ejemplo `videos.tudominio.com`) para tener HTTPS.

## Puesta en marcha paso a paso (servidor con dominio)

Es la opción recomendada: HTTPS automático y gratuito con Caddy, ya preparado en el proyecto.

**1. Apunta el dominio al servidor.** En el panel de tu proveedor de dominio crea un registro **A** con el nombre (`videos`) y la IP pública del servidor. Puede tardar unos minutos en propagarse.

**2. Abre los puertos 80 y 443** en el cortafuegos del servidor (y en el router si está en casa). El 9098 no hace falta abrirlo.

**3. Instala Docker** si no lo tienes (Ubuntu/Debian):

```bash
curl -fsSL https://get.docker.com | sh
```

**4. Descarga la plataforma y pon tu dominio:**

```bash
git clone https://github.com/Alexzafra13/videocop.git
cd videocop
echo "DOMINIO=videos.tudominio.com" > .env
```

**5. Arranca:**

```bash
docker compose -f docker-compose.yml -f docker-compose.https.yml up -d --build
```

La primera vez tarda unos minutos (compila e instala FFmpeg). Caddy pide el certificado solo.

**6. Configura la web al momento.** Abre `https://videos.tudominio.com`: aparece el asistente. Pon el nombre de la web (por ejemplo «Mark Content») y crea tu usuario de administrador (contraseña de al menos 10 caracteres). Hazlo nada más arrancar: hasta que lo completes, cualquiera que abra la web vería el asistente.

**7. Ajustes.** En el panel → **Ajustes**, escribe tu **WhatsApp** (para los botones de contacto, renovación y compra) y, si quieres, el mensaje de la pantalla de entrada.

**8. Prueba con una cuenta de prueba** desde el móvil: crea una cuenta, sube un vídeo corto, comprueba que se reproduce, que sale la marca de agua con el teléfono y que un vídeo de «Solo venta» se ve bloqueado con su vista previa.

Ver los registros: `docker compose logs -f`.

### Lista antes de abrir a tus suscriptores

- [ ] La web abre por `https://` con el candado del navegador.
- [ ] Asistente completado, nombre de la web y WhatsApp puestos en **Ajustes**.
- [ ] Vídeo de prueba convertido, con vista previa, y visto desde un móvil con una cuenta de prueba.
- [ ] Copia de seguridad programada (ver abajo) guardada fuera del servidor.
- [ ] Consentimiento por escrito de quien aparezca en los vídeos y aviso de privacidad (RGPD) para los datos de tus suscriptores.

## Otras formas de instalarla

Elige **una**: Caddy (arriba) o tu propio Nginx (abajo). No las dos a la vez, porque las dos quieren los puertos 80 y 443.

### En tu red local, sin dominio

```bash
git clone https://github.com/Alexzafra13/videocop.git
cd videocop
docker compose up -d --build
```

Abre **`http://IP-del-servidor:9098`**. Sirve para probar o para uso en casa; para que entren desde fuera usa HTTPS (sin él, las contraseñas viajan sin cifrar, el portapapeles no se puede vaciar al hacer capturas y la web no se puede instalar como app).

### Con Nginx delante (la plataforma en el 9098)

Si ya tienes **Nginx** en el servidor (o Nginx Proxy Manager, Traefik…), arranca solo la plataforma, que escucha en el **9098**:

```bash
docker compose up -d --build
```

y crea en Nginx un sitio para tu dominio que reenvíe al 9098. Por ejemplo `/etc/nginx/sites-available/videocop` (cambia `videos.tudominio.com` por tu dominio, también vale uno gratuito de DuckDNS):

```nginx
server {
    listen 80;
    server_name videos.tudominio.com;

    client_max_body_size 0;          # sin límite para subir vídeos grandes
    proxy_request_buffering off;     # la subida pasa directa, sin llenar el disco de Nginx
    proxy_read_timeout 3600s;        # subidas largas
    proxy_send_timeout 3600s;

    location / {
        proxy_pass http://127.0.0.1:9098;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Actívalo y recarga:

```bash
sudo ln -s /etc/nginx/sites-available/videocop /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

**Añade HTTPS** (gratis, también con DuckDNS; necesita el puerto 80 abierto):

```bash
sudo apt install -y certbot python3-certbot-nginx
sudo certbot --nginx -d videos.tudominio.com --redirect
```

Certbot añade el certificado a ese mismo archivo, redirige `http://` a `https://` y lo renueva solo. La plataforma detecta el HTTPS de Nginx por su cuenta y activa las cookies seguras: no hay que tocar nada en ella.

Notas:

- **Cierra el 9098 hacia Internet**: que solo se entre por Nginx. Si Nginx está instalado en el propio servidor (no en Docker), cambia en `docker-compose.yml` la línea de puertos a `"127.0.0.1:9098:9098"` y vuelve a arrancar. Si Nginx va en otro contenedor o en otra máquina, deja el puerto como está y ciérralo en el cortafuegos o el router.
- Si Nginx escucha en un puerto distinto del 80/443, la configuración de arriba ya lo tiene en cuenta (`Host $http_host` conserva el puerto).
- Con DuckDNS, tu IP de casa puede cambiar: deja configurada la actualización automática que explica duckdns.org (en el router o con su script).

### Cloudflare Tunnel (servidor en casa, sin abrir puertos)

Crea un túnel que apunte a `http://localhost:9098`. Dos cosas a tener en cuenta:

- El plan gratuito corta las **subidas de más de 100 MB**: sube los vídeos desde tu red local por `http://IP:9098`.
- Las condiciones de Cloudflare limitan servir **mucho vídeo** por su red en los planes gratuitos. Para una web de vídeo con tráfico es más seguro un VPS con la opción de Caddy de arriba.

## Copias de seguridad

Todo está en el volumen de Docker `datos` (`/data` dentro del contenedor):

```
/data/plataforma.db      cuentas, compras, sesiones, ajustes, vídeos y sus claves de cifrado
/data/videos/<id>/       vídeo convertido (cifrado), miniatura y vista previa
/data/originals/         archivos originales
```

**Importante:** sin `plataforma.db` los vídeos convertidos no se pueden descifrar. Copia siempre la base de datos junto con los vídeos:

```bash
docker compose exec videocop plataforma backup /data/copia.db
docker run --rm -v videocop_datos:/data -v "$PWD":/backup alpine \
  tar czf /backup/copia-$(date +%F).tar.gz -C /data copia.db videos originals
```

El volumen se llama `<carpeta>_datos`; compruébalo con `docker volume ls`. Guarda la copia fuera del servidor.

Para hacerla cada noche, guarda esas dos órdenes en un script (por ejemplo `/root/copia-videocop.sh`, ejecutándolo desde la carpeta `videocop`) y añádelo con `crontab -e`:

```
30 4 * * * cd /root/videocop && sh /root/copia-videocop.sh
```

## Actualizar

```bash
cd videocop
git pull
docker compose -f docker-compose.yml -f docker-compose.https.yml up -d --build
```

(Si instalaste sin Caddy, basta `docker compose up -d --build`.)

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
