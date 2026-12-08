# Videocop

Tu propia web privada de vídeos por suscripción y venta individual. Subes tus vídeos, decides cuáles entran en la suscripción y cuáles se venden sueltos, das de alta a cada cliente a mano, le envías sus datos por WhatsApp con un toque y le amplías el acceso cuando renueva. Los vídeos se ven solo dentro de la web, cifrados y con una marca de agua que identifica a quien los está viendo.

Un único programa en un solo contenedor de Docker. **Sin archivos de configuración:** se arranca y todo lo demás se hace desde el navegador.

## Ponerla en marcha

En un servidor Ubuntu/Debian con Nginx delante y la plataforma en el puerto 9098:

```bash
git clone https://github.com/Alexzafra13/videocop.git
cd videocop
sed -i 's/"9098:9098"/"127.0.0.1:9098:9098"/' docker-compose.yml
sudo docker compose up -d --build
```

Después configura Nginx y el certificado HTTPS siguiendo la [instalación desde cero](docs/instalacion.md#instalación-desde-cero-nginx-delante-plataforma-en-el-9098), abre tu dominio, elige el nombre de la web y crea tu usuario de administrador. En **Ajustes**, pon tu número de WhatsApp. Ya puedes crear cuentas y subir vídeos.

¿Sin Nginx? Con Caddy el HTTPS es automático: [ver la alternativa](docs/instalacion.md#sin-nginx-https-automático-con-caddy).

Para actualizar: `cd ~/videocop && git pull && sudo docker compose up -d --build`.

## Qué tiene

**Para tus suscriptores**
- Diseño pensado primero para el móvil: el último vídeo destacado a pantalla completa, lista cómoda de tocar y una hoja con su cuenta, los días que le quedan y un botón para renovar por WhatsApp.
- Reproductor propio: doble toque a los lados para saltar 10 s, calidad automática o elegida, pantalla completa que gira sola, y sigue donde lo dejaron.
- Se instala como una app («Añadir a pantalla de inicio») y se abre sin la barra del navegador.
- Aviso automático cuando les quedan 7 días o menos, con el mensaje de WhatsApp ya escrito.
- **Galerías de fotos** con visor a pantalla completa, y **buscador** con etiquetas.
- **Seguir viendo**, **Favoritos** y **Mis compras**.
- **Notificaciones** en el móvil o el ordenador cuando hay contenido nuevo (Web Push, sin servicios de terceros que configurar).
- Aviso de mayoría de edad (se recuerda una vez aceptado) y páginas de condiciones y privacidad.
- Vídeos con candado y **vista previa** de unos segundos para lo que aún no tienen, con botón **Comprar** o **Suscribirse** por WhatsApp.

**Para ti**
- Panel con resumen (activas, caducan pronto, caducadas, vídeos) y barra de navegación inferior en el móvil.
- Alta de cuentas de 1, 3, 6 o 12 meses con contraseña generada, y botón **Enviar por WhatsApp** con los datos listos.
- Renovar con un toque (+1, +3, +6 meses o una fecha exacta), avisar por WhatsApp a quien caduca (con los precios) y confirmarle la renovación, cambiar contraseña, cerrar su sesión, desactivar o eliminar.
- **Venta de vídeos sueltos**: cada vídeo puede estar en la suscripción, solo a la venta o en ambas, con su precio. Das acceso a lo comprado desde la cuenta del cliente; también hay cuentas de solo compras.
- **Vistas previas** automáticas, o eligiendo tú el momento y la duración.
- **Cuentas de colaborador** para quien hace vídeos contigo: solo ven sus propios vídeos, completos, y, en su panel, cuántas veces se han comprado, lo que les corresponde según su porcentaje y los suscriptores activos (con los nombres ocultos en parte, si quieres).
- **Ingresos**: precios de cada tarifa, cobros anotados solos al crear o renovar, ventas, gráfica y resumen de 12 meses, resumen del mes anterior en el panel, parte de los colaboradores y exportación a Excel. Estadísticas de vistas de cada vídeo.
- **Liquidaciones con colaboradores**: lo que les corresponde, lo pagado y lo pendiente, con su historial y su Excel.
- **Consentimientos** (DNI, contratos) guardados en privado en cada vídeo, y aviso de los que no tienen.
- **Verificación en dos pasos** para tu cuenta, con códigos de recuperación.
- Subida de vídeos con barra de progreso, también **varios a la vez**; se convierten solos a varias calidades. **Publicación programada** para el día y la hora que elijas.
- **Copias de seguridad** diarias que puedes descargar, aviso de **poco espacio** en el disco, tamaño de cada vídeo y borrado de originales.
- **Registro de actividad** del panel (quién entró, qué se cambió y cuándo).
- Miniaturas en HD y siempre en 16:9: los vídeos grabados en vertical se ven enteros sobre un fondo desenfocado. Puedes elegir el fotograma o subir tu propia imagen.

**Protección del contenido**
- Vídeo cifrado (AES-128, una clave por vídeo) que solo se entrega a sesiones con acceso vigente; al caducar, se corta en segundos.
- **Ticket de reproducción** por página y clave enmascarada: los programas y extensiones de descarga (ffmpeg, yt-dlp…) no consiguen el vídeo ni usando la sesión del suscriptor.
- **Aviso en el panel** cuando una cuenta intenta descargar, para que cierres su sesión o la desactives.
- Sin botón de descarga, sin menú contextual, sin «guardar imagen» al mantener pulsado, sin abrir el vídeo o la clave en otra pestaña, y freno de velocidad.
- Pantalla tapada al cambiar de ventana o de app y al pulsar las teclas de captura del ordenador; página en blanco al imprimir.
- Marca de agua con el teléfono del suscriptor y un código de sesión: una etiqueta discreta que aparece en sitios distintos y un mosaico casi invisible por toda la imagen. Se ve también en pantalla completa, incluso en iPhone.
- Una sola sesión por cuenta, y **detección de cuentas compartidas** (muchas redes o aparatos en 24 h), con aviso o desactivación automática.

Ninguna web puede impedir al 100 % una captura o una grabación de pantalla del móvil. Qué se bloquea, qué no, y por qué la marca de agua es tu mejor aliada: [protección del contenido](docs/proteccion.md).

## Documentación

| Guía | Para qué |
|---|---|
| [Instalación](docs/instalacion.md) | Docker, HTTPS, acceso desde Internet, copias de seguridad, actualizar |
| [Uso diario](docs/administracion.md) | Cuentas, renovaciones, WhatsApp, vídeos, ventas, vistas previas y ajustes |
| [Guía para suscriptores](docs/suscriptores.md) | Texto listo para enviar: cómo entrar, instalarla en el móvil y qué hacer si algo falla |
| [Protección del contenido](docs/proteccion.md) | Cómo se protege cada vídeo y sus límites reales |
| [Problemas frecuentes](docs/problemas.md) | Soluciones rápidas |
| [Desarrollo](docs/desarrollo.md) | Estructura del código, pruebas y rutas |

## Licencias de terceros

- [hls.js](https://github.com/video-dev/hls.js), Apache 2.0: `third_party/hls.js-LICENSE.txt`
- [Inter](https://rsms.me/inter/), SIL Open Font License 1.1: `third_party/inter-LICENSE.txt`
