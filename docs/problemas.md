# Problemas frecuentes

← [Volver al índice](../README.md)

## Para ti

**He olvidado mi contraseña de administrador.**
`docker compose exec videocop plataforma reset-admin TU_USUARIO` genera una nueva y la muestra.

**La web no abre en `http://IP:9098`.**
Comprueba que el contenedor está en marcha (`docker compose ps`) y mira los registros (`docker compose logs -f`). Si cambiaste el puerto en `docker-compose.yml`, usa el nuevo.

**La subida se corta o da error.**
- Detrás de un proxy, quita el límite de tamaño (`client_max_body_size 0;` en Nginx). Cloudflare corta las subidas de más de 100 MB en el plan gratuito: sube desde tu red local por `http://IP:9098`.
- El tamaño máximo por vídeo es 20 GB; cámbialo con `MAX_UPLOAD_GB`.

**Un vídeo se queda en «Error».**
El archivo puede estar dañado o en un formato poco habitual. Pulsa **Reintentar**; si vuelve a fallar, conviértelo a MP4 en tu ordenador y súbelo de nuevo. El motivo aparece debajo de la etiqueta.

**La conversión va muy lenta.**
Depende del procesador del servidor. Con `FFMPEG_PRESET=ultrafast` va más rápido a cambio de archivos más grandes.

**No aparecen los botones de WhatsApp.**
Pon tu número en **Ajustes → WhatsApp**. El botón «Renovar» solo aparece a quien le quedan 7 días o menos; el aviso del panel, solo en cuentas que caducan pronto o han caducado.

**El botón de WhatsApp dice que el número no existe.**
Revisa el prefijo del país en el número guardado (en Ajustes o en el menú ⋯ de la cuenta).

**Un vídeo no tiene vista previa.**
Se genera unos segundos después de terminar la conversión. Si falta, abre ✏️ en el vídeo, comprueba que la duración no está en «Sin vista previa» y pulsa **Guardar** para regenerarla.

**Alguien ha pagado un vídeo y no le aparece.**
Dale el acceso: panel → **⋯** en su cuenta → **Vídeos comprados** → elige el vídeo → **Añadir**. Si el vídeo no sale en la lista, revisa que esté en «Solo venta» o «Ambos». Que recargue la página.

**Una cuenta sale como «Sospechosa».**
Ha pedido el vídeo con un programa o extensión de descarga, o mucho más rápido de lo normal. Mira [cuentas sospechosas](administracion.md#cuentas-sospechosas).

**Los suscriptores no pueden instalarla como app.**
Hace falta HTTPS. En iPhone, solo desde Safari.

## Para tus suscriptores

**«Tu sesión se ha cerrado».** Han entrado con la misma cuenta en otro dispositivo (solo se permite uno a la vez). Que vuelvan a entrar.

**El vídeo se pausa y se tapa solo.** Es la protección: pasa al cambiar de ventana, de app, o al pulsar teclas de captura. Al volver, basta con darle a reproducir.

**El vídeo va a saltos.** Que elijan una calidad más baja en el menú **Auto**, o que esperen a tener mejor conexión.

**«No se puede reproducir el vídeo» o se queda cargando.** Recargar la página. Si sigue, usar un navegador actualizado (Safari, Chrome, Firefox, Edge). Los navegadores integrados de algunas apps (Instagram, Facebook) a veces fallan: mejor abrir el enlace en Safari o Chrome.

**«Tu suscripción ha finalizado».** Renuévales desde el panel; pueden escribirte con el botón de WhatsApp de la pantalla de entrada.
