# Protección del contenido

← [Volver al índice](../README.md)

Resumen honesto: **ninguna web puede impedir al 100 % que alguien capture o grabe su propia pantalla.** Las capturas las hace el sistema operativo, por encima del navegador, y en el móvil ni siquiera se avisa a la web. Lo que sí se puede hacer, y Videocop hace, es:

1. Que **descargar** el vídeo no sea posible con los métodos normales y sea lento y laborioso con herramientas.
2. Que **capturar** sea incómodo en el ordenador y quede tapado en los casos que el navegador detecta.
3. Que, si algo se filtra, **sepas de qué cuenta salió** gracias a la marca de agua, y puedas desactivarla.

## 1. El vídeo y su entrega

| Medida | Qué evita |
|---|---|
| Vídeo troceado (HLS) y **cifrado con AES-128**, con una clave distinta por vídeo guardada en la base de datos, nunca en una carpeta pública | Que los archivos sirvan de algo fuera de la web |
| Cada trozo y cada clave solo se entregan a una **sesión válida con acceso vigente** | Ver o descargar sin cuenta, o con una cuenta caducada. Al caducar o desactivar una cuenta, el vídeo se corta en el siguiente trozo (segundos) |
| Vídeo, clave y miniaturas **no se pueden abrir como página** (pegando la dirección o con «Abrir en pestaña nueva») | La forma más sencilla de bajarse el archivo |
| **Freno por sesión**: se permite pedir 60 trozos seguidos y luego uno por segundo (6 veces más rápido que verlo) | Los programas que intentan descargar un vídeo entero en segundos |
| Rechazo de peticiones desde otras webs y prohibición de incrustarla | Que otra web reproduzca o enlace tus vídeos |
| **Una sesión por cuenta** | Compartir la cuenta entre varias personas |
| Sin botón de descarga, sin «Imagen dentro de imagen», sin enviar a la tele (AirPlay / Chromecast) | Las vías que ofrece el propio navegador para sacar el vídeo |

## 2. En la pantalla del suscriptor

| Medida | Dónde funciona |
|---|---|
| Sin menú contextual ni arrastrar imágenes o vídeo | Todos los navegadores |
| Sin **«mantener pulsado → Guardar imagen»** en miniaturas y vídeo | iPhone y Android |
| Atajos de **guardar, imprimir, ver código y herramientas de desarrollo** bloqueados (Ctrl/Cmd+S, P, U, F12, Ctrl+Mayús+I/J/C) | Ordenador |
| Al pulsar **Impr Pant**, **Win+Mayús+S** o **Cmd+Mayús+3/4/5**, la pantalla se tapa unos segundos y se vacía el portapapeles | Ordenador (Windows y Mac) |
| Al **cambiar de ventana o de app**, el vídeo se pausa y la pantalla se tapa con «Contenido protegido» | Todos; en el ordenador hace que las herramientas de recorte y la grabación de otra ventana capturen una pantalla negra |
| Al **imprimir** o guardar como PDF sale una página en blanco | Todos |
| Si alguien borra u oculta la marca de agua con las herramientas del navegador, el vídeo se pausa y la marca vuelve | Todos |

## 3. La marca de agua

Cada vídeo lleva encima, mientras se reproduce:

- Una etiqueta con **el usuario y un código de sesión** (por ejemplo `laura23 · 7ec9e3`) que cambia de sitio cada 8 segundos.
- Un **mosaico casi invisible** con el mismo texto repetido en diagonal por toda la imagen, para que recortar una esquina no baste.

Se ve también **en pantalla completa en todos los dispositivos, iPhone incluido**: en iPhone se usa una pantalla completa propia en lugar de la nativa de iOS, que la ocultaría.

Si encuentras un vídeo tuyo publicado, mira la marca, busca la cuenta en el panel y **desactívala**. El código de sesión te dice además que fue esa sesión concreta.

## Lo que no se puede evitar (y por qué)

- **Captura o grabación de pantalla en el móvil** (botones físicos, Centro de control, grabador de Android): el sistema no avisa a la web. Ni las grandes plataformas lo evitan sin una app nativa o DRM. La marca de agua es la respuesta.
- **Grabar la pantalla con otro dispositivo** (otra cámara apuntando a la pantalla): imposible de detectar. La marca de agua sale en la grabación.
- **Alguien con conocimientos técnicos** puede extraer la clave desde su propio navegador mientras tiene la sesión abierta y montar el vídeo, despacio por el freno. La marca de agua no forma parte del archivo, así que en este caso no aparece; por eso importan la sesión única, el freno y revocar cuentas sospechosas.
- **Herramientas de captura que no quitan el foco a la ventana** en el ordenador (algunas extensiones o programas de grabación configurados de antemano): no siempre se detectan.

### ¿Y el DRM de Netflix?

Las plataformas grandes usan DRM (Widevine, FairPlay): el vídeo se descifra en un chip protegido y las capturas salen en negro. Requiere un contrato y un servidor de licencias de pago con Google y Apple, y aun así no impide grabar con otra cámara. Para una web privada como esta, la combinación de cifrado, sesión única, freno y marca de agua es lo razonable.

## Recomendaciones

- Usa **HTTPS** siempre (sin él, el portapapeles no se puede vaciar y las contraseñas viajan en claro).
- No subas el original a ningún otro sitio y guarda las copias de seguridad en un lugar privado.
- Revisa de vez en cuando las cuentas que «nunca» entran o que entran desde muchos sitios, y renueva solo a quien conoces.
- Ten el consentimiento por escrito de cualquier persona que aparezca en tus vídeos, cumple la normativa de protección de datos (RGPD) con la información de tus suscriptores y declara los ingresos. Revisa las leyes de tu país sobre el contenido que publicas.
