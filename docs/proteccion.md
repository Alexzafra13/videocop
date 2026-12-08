# Protección del contenido

← [Volver al índice](../README.md)

Resumen honesto: **ninguna web puede impedir al 100 % que alguien capture o grabe su propia pantalla.** Las capturas las hace el sistema operativo, por encima del navegador, y en el móvil ni siquiera se avisa a la web. Lo que sí se puede hacer, y Videocop hace, es:

1. Que **descargar** el vídeo no sea posible desde el navegador ni con los programas y extensiones de descarga habituales, y que si alguien lo intenta **te enteres**.
2. Que **capturar** sea incómodo en el ordenador y quede tapado en los casos que el navegador detecta.
3. Que, si algo se filtra, **sepas de qué cuenta salió** gracias a la marca de agua, y puedas desactivarla.

## 1. El vídeo y su entrega

| Medida | Qué evita |
|---|---|
| Vídeo troceado (HLS) y **cifrado con AES-128**, con una clave distinta por vídeo guardada en la base de datos, nunca en una carpeta pública | Que los archivos sirvan de algo fuera de la web |
| Cada trozo y cada clave solo se entregan a una **sesión válida con acceso vigente** | Ver o descargar sin cuenta, o con una cuenta caducada. Al caducar o desactivar una cuenta, el vídeo se corta en el siguiente trozo (segundos) |
| **Ticket de reproducción**: al abrir un vídeo, la página recibe un código propio, ligado a esa sesión y a ese vídeo, que caduca a las 2 horas sin usarse. Las listas, los trozos y la clave **solo se entregan con ese ticket**, no basta con estar conectado | Los programas de descarga (ffmpeg, yt-dlp…) y las extensiones del navegador que copian la dirección del vídeo y la piden por su cuenta con la sesión del suscriptor: reciben un «no autorizado» |
| La **clave viaja enmascarada**: solo el reproductor de la web sabe convertirla en la clave buena | Aunque alguien capture el tráfico (o copie el ticket de la página), la clave que ve no descifra nada: ffmpeg da «datos no válidos» |
| Vídeo, clave y miniaturas **no se pueden abrir como página** (pegando la dirección o con «Abrir en pestaña nueva») ni pedirse desde fuera de una página (extensiones) | La forma más sencilla de bajarse el archivo |
| **Freno por sesión**: se permite pedir 60 trozos seguidos y luego uno por segundo (6 veces más rápido que verlo) | Los programas que intentan descargar un vídeo entero en segundos |
| Rechazo de peticiones desde otras webs y prohibición de incrustarla | Que otra web reproduzca o enlace tus vídeos |
| **Aviso de descarga en el panel** (ver abajo) | Que un intento pase desapercibido |
| **Una sesión por cuenta** | Compartir la cuenta entre varias personas |
| Sin botón de descarga, sin «Imagen dentro de imagen», sin enviar a la tele (AirPlay / Chromecast) | Las vías que ofrece el propio navegador para sacar el vídeo |

Si un suscriptor deja la página abierta mucho rato o reinicias el servidor, su ticket caduca: el reproductor recarga la página solo y sigue por donde iba.

### Avisos de descarga

El reproductor de la web siempre pide el vídeo con su ticket y a ritmo normal. Cuando una cuenta:

- pide el vídeo o la clave **sin ticket** (lo que hace un programa de descarga con la sesión del suscriptor), o
- choca una y otra vez con el **freno de velocidad** (30 veces en 10 minutos),

el panel muestra arriba un aviso rojo y la cuenta aparece marcada como **Sospechosa**, con el motivo y cuándo pasó. Tú decides: cerrarle la sesión, cambiarle la contraseña, desactivarla o, si fue un error, **Quitar aviso de descarga** desde su menú. No se bloquea nada automáticamente.

Las **vistas previas** son la excepción a propósito: clips cortos (5 a 30 segundos), sin sonido, en calidad media y sin cifrar, que solo ven cuentas activas. Son un tráiler: no elijas para ellas lo que no quieras que circule.

## 2. En la pantalla del suscriptor

| Medida | Dónde funciona |
|---|---|
| Sin menú contextual ni arrastrar imágenes o vídeo | Todos los navegadores |
| Sin **«mantener pulsado → Guardar imagen»** en miniaturas y vídeo | iPhone y Android |
| Atajos de **guardar, imprimir, ver código y herramientas de desarrollo** bloqueados (Ctrl/Cmd+S, P, U, F12, Ctrl+Mayús+I/J/C) | Ordenador |
| Al pulsar **Impr Pant**, **Win+Mayús+S** o **Cmd+Mayús+3/4/5**, la pantalla se tapa unos segundos y se vacía el portapapeles | Ordenador (Windows y Mac) |
| Al **cambiar de ventana o de app**, el vídeo se pausa y la pantalla se tapa con «Contenido protegido» | Todos; en el ordenador hace que las herramientas de recorte y la grabación de otra ventana capturen una pantalla negra |
| Al **imprimir** o guardar como PDF sale una página en blanco | Todos |
| Si alguien borra, oculta o encoge la marca de agua con las herramientas del navegador (también con reglas CSS), el vídeo se pausa y no deja reproducir hasta que la marca vuelve a verse | Todos |

## 3. La marca de agua

Cada vídeo lleva encima, mientras se reproduce, **el teléfono completo del suscriptor y un código de sesión** (por ejemplo `+34 611 222 333 · 7ec9e3`). Si la cuenta no tiene teléfono guardado, se usa su usuario. Va en dos capas:

- Una **etiqueta discreta** que aparece unos 7 segundos, desaparece y vuelve a salir en otro sitio entre 18 y 35 segundos después. Al no saber dónde saldrá, es difícil de recortar o difuminar.
- Un **mosaico casi invisible** con el mismo texto repetido en diagonal por toda la imagen, siempre presente, para que recortar una esquina o cortar los trozos sin etiqueta no baste.

Ver su propio número en el vídeo es lo que más disuade de grabarlo y compartirlo. Avisa a tus suscriptores de que la marca lleva su teléfono (la [guía para suscriptores](suscriptores.md) ya lo dice).

Se ve también **en pantalla completa en todos los dispositivos, iPhone incluido**: en iPhone se usa una pantalla completa propia en lugar de la nativa de iOS, que la ocultaría.

Si encuentras un vídeo tuyo publicado, mira la marca, busca la cuenta en el panel y **desactívala**. El código de sesión te dice además que fue esa sesión concreta.

## Lo que no se puede evitar (y por qué)

- **Captura o grabación de pantalla en el móvil** (botones físicos, Centro de control, grabador de Android): el sistema no avisa a la web. Ni las grandes plataformas lo evitan sin una app nativa o DRM. La marca de agua es la respuesta.
- **Grabar la pantalla con otro dispositivo** (otra cámara apuntando a la pantalla): imposible de detectar. La marca de agua sale en la grabación.
- **Alguien con conocimientos de programación y tiempo.** Los programas y extensiones de descarga ya no funcionan, pero el código del reproductor está en la página, y quien lo estudie puede imitar lo que hace (pedir el ticket, quitar la máscara) y escribirse su propio descargador. Es trabajo a medida, no un clic, y aun así va frenado (un vídeo de una hora tarda unos 9 minutos) y lo normal es que salte el aviso en el panel. **La marca de agua va pintada encima del reproductor y no aparece en un archivo descargado así.** Sin DRM no hay forma de cerrar esta puerta del todo; lo que se ha hecho es ponerla lo más alta posible.
- **Herramientas de captura que no quitan el foco a la ventana** en el ordenador (algunas extensiones o programas de grabación configurados de antemano): no siempre se detectan.

### ¿Se puede hacer que el vídeo salga en negro al grabar?

Solo con DRM de verdad, porque lo que pone el vídeo en negro es el propio sistema (iOS, Android, Windows) cuando el vídeo se descifra en una zona protegida del dispositivo. Ningún código de la web puede hacerlo por su cuenta: un cifrado inventado se descifra en el navegador y se puede capturar igual.

| Dónde | Vía | Coste |
|---|---|---|
| iPhone, iPad y Mac con Safari | **FairPlay** con servidor de claves propio | Cuenta de Apple Developer de pago (anual) y que Apple apruebe la solicitud. **No se usa.** |
| Android | Una **app propia** que abra la web y marque la ventana como segura: las capturas y grabaciones de la app salen en negro (la app entera, no solo el vídeo). Se instala desde tu web, sin tienda | Gratis |
| Android (en el navegador) | Widevine | Solo a través de proveedores de pago. **No se usa.** |
| Ordenador | Ninguna fiable y gratuita | — |

Ninguna de estas vías impide grabar la pantalla con otra cámara, por eso la marca de agua sigue siendo imprescindible.

## Recomendaciones

- Mira el panel de vez en cuando: si una cuenta sale como **Sospechosa**, actúa (cerrar sesión, contraseña nueva o desactivar).
- Usa **HTTPS** siempre (sin él, el portapapeles no se puede vaciar y las contraseñas viajan en claro).
- No subas el original a ningún otro sitio y guarda las copias de seguridad en un lugar privado.
- Revisa de vez en cuando las cuentas que «nunca» entran o que entran desde muchos sitios, y renueva solo a quien conoces.
- Ten el consentimiento por escrito de cualquier persona que aparezca en tus vídeos, cumple la normativa de protección de datos (RGPD) con la información de tus suscriptores y declara los ingresos. Revisa las leyes de tu país sobre el contenido que publicas.
