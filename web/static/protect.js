// Protección del contenido en el navegador del suscriptor.
//
// Ninguna web puede bloquear del todo las capturas de pantalla: el sistema
// operativo las hace por encima del navegador. Lo que sí se puede hacer, y se hace
// aquí, es ponerlo difícil en los casos habituales:
//   - Sin menú contextual, sin arrastrar y sin «mantener pulsado → guardar imagen».
//   - Atajos de guardar, imprimir, ver código y herramientas de desarrollo bloqueados.
//   - Al pulsar Impr Pant o las combinaciones de captura de Windows y Mac, se tapa el
//     contenido y se vacía el portapapeles.
//   - Al cambiar de ventana o de app, el vídeo se pausa y la pantalla se tapa, así las
//     herramientas de recorte y de grabación de otra ventana capturan una pantalla negra.
//   - Al imprimir, la página sale en blanco.
// La marca de agua del reproductor identifica la cuenta si, aun así, algo se filtra.
(function () {
  "use strict";

  var doc = document;
  var root = doc.documentElement;

  // ---------- pantalla de protección ----------
  var shield = doc.createElement("div");
  shield.className = "shield";
  shield.setAttribute("aria-hidden", "true");
  shield.innerHTML = '<svg class="i"><use href="#i-lock"/></svg><strong>Contenido protegido</strong>' +
    "<span>Vuelve a esta ventana para seguir viendo.</span>";
  doc.body.appendChild(shield);

  var holdTimer = null;
  var blurred = false;

  function fsElement() { return doc.fullscreenElement || doc.webkitFullscreenElement || null; }

  function pauseAll() {
    var vids = doc.getElementsByTagName("video");
    for (var i = 0; i < vids.length; i++) {
      try { vids[i].pause(); } catch (e) {}
    }
  }

  function on() {
    // En pantalla completa solo se pinta ese elemento: la protección tiene que ir dentro.
    var host = fsElement() || doc.querySelector(".player.pseudo-fs") || doc.body;
    if (shield.parentNode !== host) host.appendChild(shield);
    root.classList.add("shielded");
  }
  function off() {
    if (blurred) return;
    root.classList.remove("shielded");
  }
  // Tapa durante un rato (atajos de captura), aunque la ventana no pierda el foco.
  function hold(ms) {
    on();
    pauseAll();
    clearTimeout(holdTimer);
    holdTimer = setTimeout(off, ms);
  }

  function wipeClipboard() {
    try {
      if (navigator.clipboard && window.isSecureContext) navigator.clipboard.writeText(" ").catch(function () {});
    } catch (e) {}
  }

  // ---------- foco y visibilidad ----------
  window.addEventListener("blur", function () { blurred = true; on(); pauseAll(); });
  window.addEventListener("focus", function () { blurred = false; clearTimeout(holdTimer); holdTimer = setTimeout(off, 250); });
  doc.addEventListener("visibilitychange", function () {
    if (doc.hidden) { blurred = true; on(); pauseAll(); }
    else if (doc.hasFocus()) { blurred = false; off(); }
  });
  window.addEventListener("pagehide", function () { on(); pauseAll(); });
  window.addEventListener("pageshow", function (e) { if (e.persisted) { blurred = false; off(); } });
  window.addEventListener("beforeprint", function () { on(); pauseAll(); });
  window.addEventListener("afterprint", function () { hold(800); });

  // ---------- ratón y toque ----------
  doc.addEventListener("contextmenu", function (e) {
    var t = e.target;
    if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA")) return;
    e.preventDefault();
  });
  doc.addEventListener("dragstart", function (e) { e.preventDefault(); });
  doc.addEventListener("copy", function (e) {
    var t = e.target;
    if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA")) return;
    e.preventDefault();
  });

  // ---------- teclado ----------
  function blocked(e) {
    var k = (e.key || "").toLowerCase();
    var mod = e.ctrlKey || e.metaKey;
    if (k === "printscreen" || k === "f12") return true;
    if (mod && (k === "s" || k === "p" || k === "u")) return true;               // guardar, imprimir, código
    if (mod && e.shiftKey && (k === "i" || k === "j" || k === "c" || k === "s")) return true; // herramientas, recortes
    if (e.metaKey && e.altKey && (k === "i" || k === "j" || k === "c" || k === "u")) return true; // Mac
    return false;
  }

  doc.addEventListener("keydown", function (e) {
    // Mac: Cmd+Mayús (+3/4/5) · Windows: Win+Mayús (+S). Se tapa en cuanto se pulsa la combinación.
    if (e.metaKey && e.shiftKey) { hold(4000); }
    if (blocked(e)) {
      e.preventDefault();
      e.stopPropagation();
      hold(2500);
      if ((e.key || "").toLowerCase() === "printscreen") wipeClipboard();
    }
  }, true);

  // Windows solo avisa de Impr Pant al soltarla, cuando la captura ya está en el portapapeles.
  doc.addEventListener("keyup", function (e) {
    if ((e.key || "").toLowerCase() === "printscreen") {
      wipeClipboard();
      hold(2500);
    }
  }, true);
})();
