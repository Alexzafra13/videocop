# Instalación

← [Volver al índice](../README.md)

## Lo que necesitas

- Un servidor con **Ubuntu o Debian**: un VPS (Hetzner, OVH, Contabo…) o un mini PC en casa. 2 núcleos y 2 GB de RAM bastan; más núcleos = conversiones más rápidas.
- Espacio en disco: cada hora de vídeo en 1080p ocupa unos 4 GB entre las tres calidades, más el original si lo guardas.
- Un **dominio** apuntando a la IP del servidor. Vale uno gratuito de [DuckDNS](https://www.duckdns.org) (`tuweb.duckdns.org`).
- Los puertos **80 y 443** abiertos hacia el servidor (en el router si está en casa).

No hay que crear carpetas ni archivos de configuración: todo viene en el proyecto.

En los ejemplos, cambia `videos.tudominio.com` por tu dominio.

## Instalación desde cero (Nginx delante, plataforma en el 9098)

### 1. Instalar Docker, git y Nginx

```bash
sudo apt update
sudo apt install -y git nginx
curl -fsSL https://get.docker.com | sudo sh
```

Si ya tenías alguno, se salta solo. Comprueba Docker con `sudo docker run --rm hello-world` (debe salir «Hello from Docker!»).

### 2. Descargar la plataforma

```bash
cd ~
git clone https://github.com/Alexzafra13/videocop.git
cd videocop
```

Se crea la carpeta `~/videocop` con todo, incluido `docker-compose.yml`.

### 3. Que el 9098 solo se vea desde Nginx

```bash
sed -i 's/"9098:9098"/"127.0.0.1:9098:9098"/' docker-compose.yml
```

Así nadie puede entrar desde fuera por el 9098 saltándose Nginx. (Si tu Nginx va en otro contenedor o en otra máquina, sáltate este paso y cierra el 9098 en el cortafuegos o el router.)

### 4. Arrancar

```bash
sudo docker compose up -d --build
```

La primera vez tarda unos minutos (compila e instala FFmpeg). Comprueba que está en marcha:

```bash
sudo docker compose ps
curl -I http://127.0.0.1:9098      # debe responder «303» (te manda al asistente)
```

Arranca sola cada vez que se reinicia el servidor.

### 5. Configurar Nginx

Copia el bloque entero, cambiando el dominio:

```bash
sudo tee /etc/nginx/sites-available/videocop > /dev/null <<'EOF'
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
EOF
sudo ln -s /etc/nginx/sites-available/videocop /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

`nginx -t` debe decir «syntax is ok» y «test is successful».

### 6. Asistente inicial (hazlo nada más arrancar)

Abre `http://videos.tudominio.com`. Pon el nombre de la web y crea tu usuario de administrador (contraseña de 10 caracteres o más). Hasta que lo completes, cualquiera que abra la web vería el asistente.

Después, en el panel → **Ajustes**, escribe tu **WhatsApp** (para los botones de contacto, renovación y compra) y, si quieres, el mensaje de la pantalla de entrada.

### 7. HTTPS gratis

```bash
sudo apt install -y certbot python3-certbot-nginx
sudo certbot --nginx -d videos.tudominio.com --redirect
```

Certbot añade el certificado al archivo de Nginx, redirige `http://` a `https://` y lo renueva solo. La plataforma detecta el HTTPS por su cuenta: no hay que tocar nada en ella.

Hazlo siempre: sin HTTPS las contraseñas viajan sin cifrar, el portapapeles no se puede vaciar al hacer capturas y la web no se puede instalar como app.

### 8. Prueba antes de abrir

- [ ] La web abre por `https://` con el candado del navegador.
- [ ] Nombre de la web y WhatsApp puestos en **Ajustes**.
- [ ] Un vídeo corto subido, convertido y con vista previa.
- [ ] Visto desde un móvil con una cuenta de prueba: se reproduce, lleva la marca de agua con el teléfono, y un vídeo de «Solo venta» sale bloqueado con su vista previa.
- [ ] Copia de seguridad programada (ver abajo) guardada fuera del servidor.
- [ ] Consentimiento por escrito de quien aparezca en los vídeos y aviso de privacidad (RGPD) para los datos de tus suscriptores.

### Si algo falla

- **Error 502** al abrir la web: la plataforma no está en marcha. Mira `sudo docker compose ps` y `sudo docker compose logs -f` (desde `~/videocop`).
- **No carga desde fuera**: el dominio no apunta a tu IP actual (con DuckDNS, deja activa la actualización automática de la IP en el router o con su script) o los puertos 80/443 están cerrados.
- **«Origen no permitido» al entrar**: actualiza la plataforma (ver «Actualizar»); las versiones antiguas no aceptaban algunos proxies.
- **La subida se corta**: falta `client_max_body_size 0;` en el archivo de Nginx.

## Otras formas de instalarla

### Sin Nginx: HTTPS automático con Caddy

Si el servidor no tiene ya un Nginx, el proyecto trae Caddy preparado (certificado incluido). Haz los pasos 1 y 2 de arriba (sin instalar `nginx`) y:

```bash
echo "DOMINIO=videos.tudominio.com" > .env
sudo docker compose -f docker-compose.yml -f docker-compose.https.yml up -d --build
```

Abre `https://videos.tudominio.com` y sigue desde el paso 6. Para actualizar, usa la misma orden en lugar de la del apartado «Actualizar». No combines Caddy y Nginx: los dos quieren los puertos 80 y 443.

### En tu red local, solo para probar

Pasos 1, 2 y 4 (sin el 3) y abre `http://IP-del-servidor:9098`.

### Nginx Proxy Manager, Traefik u otro proxy

Arranca la plataforma (pasos 1, 2 y 4) y crea un proxy de tu dominio a `http://IP-del-servidor:9098` **sin límite de tamaño de subida** y con tiempos de espera largos. La plataforma detecta sola el HTTPS del proxy.

### Cloudflare Tunnel

Crea un túnel que apunte a `http://localhost:9098`. Dos cosas a tener en cuenta:

- El plan gratuito corta las **subidas de más de 100 MB**: sube los vídeos desde tu red local por `http://IP:9098`.
- Las condiciones de Cloudflare limitan servir **mucho vídeo** por su red en los planes gratuitos. Para una web de vídeo con tráfico es más seguro un servidor con Nginx o Caddy.

## Notificaciones

Los avisos de contenido nuevo funcionan sin configurar nada: la web crea sus claves la primera vez y envía los avisos a los servicios de Google, Apple y Mozilla, así que el servidor necesita salida a internet por HTTPS (con Docker la tiene por defecto). Hace falta que la web vaya por **HTTPS**, como para instalarla como app.

## Copias de seguridad

Todo está en el volumen de Docker `datos` (`/data` dentro del contenedor):

```
/data/plataforma.db      cuentas, compras, sesiones, ajustes, vídeos y sus claves de cifrado
/data/videos/<id>/       vídeo convertido (cifrado), miniatura y vista previa
/data/originals/         archivos originales
/data/copias/            copias diarias de la base de datos (las hace la web sola; se guardan 14)
/data/consentimientos/   DNI y contratos de cada vídeo
```

**Importante:** sin `plataforma.db` los vídeos convertidos no se pueden descifrar. Guarda siempre la base de datos junto con los vídeos.

### Copia automática cada noche

La web ya hace sola una copia diaria de la base de datos en `/data/copias`, y puedes descargarlas desde **Ajustes → Copias de seguridad**. Pero esas copias están en el mismo disco que todo lo demás: si el disco falla, se pierden con él. Descarga una de vez en cuando, o deja que el servidor las saque a una carpeta tuya cada noche.

Crea el script una vez (copia el bloque entero):

```bash
mkdir -p ~/copias
cat > ~/copia-videocop.sh <<EOF
#!/bin/sh
# Copia de la base de datos (cuentas, compras, claves) cada noche; se guardan 14 días.
cd $HOME/videocop || exit 1
docker compose exec -T videocop plataforma backup /data/copia.db
docker run --rm -v videocop_datos:/data -v $HOME/copias:/backup alpine \\
  sh -c 'cp /data/copia.db /backup/plataforma-\$(date +%F).db'
find $HOME/copias -name 'plataforma-*.db' -mtime +14 -delete
EOF
chmod +x ~/copia-videocop.sh
(sudo crontab -l 2>/dev/null; echo "30 4 * * * $HOME/copia-videocop.sh") | sudo crontab -
```

Pruébalo con `sudo ~/copia-videocop.sh` y mira que aparece un archivo en `~/copias`.

### Copia de los vídeos

Los vídeos y las fotos (en `videos`) ocupan mucho y no cambian, así que basta copiarlos de vez en cuando (y tras subir vídeos nuevos) a otro disco o a otro sitio:

```bash
cd ~/videocop
sudo docker compose exec videocop plataforma backup /data/copia.db
sudo docker run --rm -v videocop_datos:/data -v ~/copias:/backup alpine \
  tar czf /backup/completa-$(date +%F).tar.gz -C /data copia.db videos originals consentimientos
```

`consentimientos` guarda los DNI y contratos que subes en cada vídeo: trata esa copia con cuidado.

Lleva `~/copias` fuera del servidor (otro ordenador, un disco externo, almacenamiento en la nube): una copia en el mismo disco no sirve si el disco falla.

El volumen se llama `<carpeta>_datos` (`videocop_datos` si clonaste en `videocop`); compruébalo con `sudo docker volume ls`.

## Actualizar

```bash
cd ~/videocop
git pull
sudo docker compose up -d --build
```

(Con Caddy: `sudo docker compose -f docker-compose.yml -f docker-compose.https.yml up -d --build`.)

Si `git pull` se queja de que `docker-compose.yml` tiene cambios (el del paso 3), guárdalos, actualiza y vuelve a aplicarlos:

```bash
git stash && git pull && git stash pop
```

Los datos se conservan y la base de datos se actualiza sola si hace falta. Si se estaba convirtiendo un vídeo, la conversión se reanuda al arrancar.

## Órdenes útiles

```bash
cd ~/videocop

# Ver qué está pasando
sudo docker compose logs -f

# Reiniciar
sudo docker compose restart

# Has olvidado tu contraseña de administrador (o perdido el móvil de la
# verificación en dos pasos): genera una nueva y desactiva la verificación
sudo docker compose exec videocop plataforma reset-admin TU_USUARIO

# Copia de la base de datos con el servidor en marcha
sudo docker compose exec videocop plataforma backup /data/copia.db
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
