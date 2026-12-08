# Desarrollo

← [Volver al índice](../README.md)

Necesitas Go 1.24+ y FFmpeg.

```bash
go test ./...      # incluye una conversión real con FFmpeg
DATA_DIR=./data go run ./cmd/plataforma
# → http://localhost:9098
```

## Estructura

```
cmd/plataforma/      arranque y órdenes (reset-admin, backup)
internal/config/     configuración desde variables de entorno
internal/store/      base de datos SQLite (cuentas, sesiones, vídeos, compras, ajustes) y migraciones
internal/transcode/  conversión a HLS cifrado con FFmpeg (cola, progreso, miniaturas, vistas previas)
internal/server/     web: sesiones, seguridad, tickets, avisos, acceso por vídeo, galería, reproductor, panel, WhatsApp, modo app
web/templates/       plantillas HTML (base.html define cabeceras, iconos y la marca)
web/static/          app.css, app.js (formularios y hojas), player.js, protect.js, hls.js y fuentes
```

Todo lo de `web/` va incrustado en el ejecutable: el contenedor final es un solo binario más FFmpeg. `docker-compose.https.yml` y `Caddyfile` añaden Caddy delante para el HTTPS.

## Principios de la interfaz

- **Primero el móvil.** Por debajo de 720 px los menús y formularios se abren como hojas inferiores, la galería pasa a destacado a todo el ancho más lista compacta, el reproductor va de borde a borde y fijo arriba, y el panel usa barra de navegación inferior.
- **Sin dependencias de interfaz ni JavaScript en línea**: la CSP es `script-src 'self'; style-src 'self'`. Los estilos dinámicos se aplican desde JS con CSSOM (`el.style`).
- Funciona sin JavaScript para todo excepto reproducir: los menús son `<details>` y los formularios, envíos normales.
- Colores y medidas en variables CSS al principio de `app.css` (rosa de la marca: `--accent` y `--grad`).
- **Logo**: `web/static/brand/logo.png` y `logo.webp` (960×490, fondo transparente). Para cambiarlo, sustituye los dos archivos con el mismo nombre y recompila. El icono de la app (pantalla de inicio) se dibuja en `pwa.go`.

## Rutas

| Ruta | Quién | Qué |
|---|---|---|
| `GET /setup`, `POST /setup` | Nadie aún | Asistente del primer arranque |
| `GET /login`, `POST /login`, `POST /logout` | Todos | Sesión |
| `GET /` | Suscriptor | Galería |
| `GET /v/{id}` | Suscriptor | Reproductor y «Más vídeos» |
| `GET /media/{id}/…`, `GET /key/{id}`, `GET /thumb/{id}` | Suscriptor | Listas y trozos HLS, clave AES y miniatura |
| `GET /preview/{id}` | Cualquier cuenta activa | Vista previa (MP4 corto sin cifrar) |
| `GET /admin` | Admin | Panel |
| `POST /admin/users[/{id}/extend\|expiry\|phone\|alert/clear\|purchases\|purchases/remove\|password\|logout\|disable\|enable\|delete]` | Admin | Cuentas y compras |
| `POST /admin/videos[/{id}\|/retry\|/delete]`, `GET /admin/videos/{id}` | Admin | Vídeos |
| `GET /admin/api/videos` | Admin | Progreso de conversión (JSON) |
| `GET/POST /admin/colaboradores`, `POST /admin/colaboradores/opciones`, `POST /admin/users/{id}/videos` | Admin | Colaboradores, privacidad y sus vídeos |
| `GET /colaborador` | Colaborador | Sus vídeos, ventas y suscriptores |
| `GET /admin/cuenta`, `POST /admin/cuenta/usuario\|clave\|sesiones` | Admin | Tu cuenta: usuario, contraseña y sesiones |
| `GET/POST /admin/ajustes` | Admin | Nombre, WhatsApp y mensaje de entrada |
| `GET /manifest.webmanifest`, `/icon-192.png`, `/icon-512.png`, `/apple-touch-icon.png` | Todos | Modo app; el icono se dibuja al arrancar |

## Protección en el servidor

- `requireMedia` (en `auth.go`): sesión válida con acceso, nada de peticiones de otras webs (`Sec-Fetch-Site: cross-site`), sin página de origen (`none`, extensiones) ni de navegación directa (`Sec-Fetch-Dest: document`).
- Tickets (en `tickets.go`): `handlePlayer` emite un ticket por página (sesión + vídeo, 2 h sin uso, 12 h máximo, en memoria) y lo pasa en `data-pt`, con la máscara mezclada en `data-pk`. `/media` y `/key` exigen la cabecera `X-Play-Ticket`: sin ella, 403 y aviso; con uno caducado, 412 y `player.js` recarga la página. `/key` devuelve la clave XOR la máscara y el cargador propio de hls.js la deshace. El reproductor nativo de los iPhone antiguos (sin MSE) lleva el ticket en `?t=`: las listas se reescriben para añadirlo a cada dirección y la clave se entrega sin máscara solo a agentes de Apple.
- Avisos (en `suspicion.go`): una petición sin ticket o 30 frenazos en 10 minutos guardan `users.alert`/`alert_at` (como mucho una vez por hora); el panel los muestra y `POST /admin/users/{id}/alert/clear` los quita.
- `segLimiter` (en `media_guard.go`): cubo de fichas por sesión para los trozos `.ts` (ráfaga de 60, uno por segundo). Responde 429 y el reproductor reintenta.
- Cabeceras: CSP estricta, `frame-ancestors 'none'`, `X-Robots-Tag: noindex`, `Permissions-Policy` sin captura de pantalla ni imagen dentro de imagen.

La protección del navegador está en `web/static/protect.js` (solo se carga para suscriptores) y la marca de agua en `player.js`. Detalles y límites en [protección del contenido](proteccion.md).

## Acceso por vídeo y ventas

- `videos.access`: `sub` (suscripción), `buy` (solo venta) o `both`; `price_cents`. Tabla `purchases (user_id, video_id)`.
- `canWatch` (en `access.go`): administrador, o `InSubscription && Subscribed`, o `ForSale && comprado`. Se comprueba al emitir el ticket en `handlePlayer` y en cada petición a `/media` y `/key` (`ticketOK`), así que retirar una compra o terminar la suscripción corta el vídeo al momento.
- `HasAccess` ya solo significa «cuenta activa» (puede entrar); `Subscribed` es la suscripción. `expires_at = 0` es una cuenta de solo compras (`PurchaseOnly`).
- Vistas previas (en `transcode/preview.go`): `RequestPreview` las genera de una en una desde la variante `v0` del HLS (copia la lista con la clave en un archivo temporal), con `preview_start` (-1 = 15 % del vídeo) y `preview_len` (0 = sin vista previa). Se piden al terminar cada conversión, al guardar cambios y al arrancar para las que falten.

## Colaboradores

- `users.role = 'collab'` (`store.RoleCollaborator`, `User.IsCollab`). No salen en `ListSubscribers` ni son «solo compras».
- Tabla `video_collaborators (video_id, user_id, share)`: `share` es el porcentaje de cada venta suelta. `canWatch` deja ver el vídeo completo a sus colaboradores, y `visibleTo`/`mayList` esconden a un colaborador los vídeos que no son suyos (galería, «Más vídeos», página, miniatura y vista previa).
- `purchases.price_cents` guarda el precio al comprar; `SalesOf` usa el actual si es 0 (compras antiguas).
- El panel (`collab.go`) oculta los nombres con `maskName` salvo el ajuste `collab_names = 1`.

## Base de datos

SQLite en `/data/plataforma.db`. Las columnas nuevas se añaden al arrancar con `addColumn` en `store.go`, sin perder datos (ver `TestMigrateAddsPhone`). El WhatsApp se guarda solo con dígitos y prefijo de país (`normalizePhone`).
