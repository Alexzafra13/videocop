// Galería de fotos: abre las fotos a pantalla completa con la marca de agua,
// con flechas, teclado y deslizar el dedo.
(function () {
  "use strict";
  var grid = document.querySelector(".photo-grid");
  var lb = document.querySelector(".lightbox");
  if (!grid || !lb) return;
  var links = Array.prototype.slice.call(grid.querySelectorAll(".photo-cell"));
  var img = lb.querySelector(".lb-img");
  var count = lb.querySelector(".lb-count");
  var wm = lb.querySelector(".lb-wm");
  var text = grid.getAttribute("data-wm") || "";
  for (var k = 0; k < 24; k++) {
    var s = document.createElement("span");
    s.textContent = text;
    wm.appendChild(s);
  }
  var cur = -1;
  var opener = null;

  function show(i) {
    if (!links.length) return;
    cur = (i + links.length) % links.length;
    img.src = links[cur].getAttribute("href");
    count.textContent = (cur + 1) + " / " + links.length;
    // Precarga la siguiente.
    var next = new Image();
    next.src = links[(cur + 1) % links.length].getAttribute("href");
  }
  function open(i) {
    opener = document.activeElement;
    lb.hidden = false;
    document.documentElement.classList.add("lb-open");
    show(i);
    lb.querySelector(".lb-close").focus();
    // Android y ordenador: pantalla completa de verdad, sin barras del navegador.
    var rf = lb.requestFullscreen || lb.webkitRequestFullscreen;
    if (rf) { try { var p = rf.call(lb); if (p && p.catch) p.catch(function () {}); } catch (e) {} }
  }
  function close() {
    if (document.fullscreenElement || document.webkitFullscreenElement) {
      try { (document.exitFullscreen || document.webkitExitFullscreen).call(document); } catch (e) {}
    }
    lb.hidden = true;
    img.removeAttribute("src");
    document.documentElement.classList.remove("lb-open");
    if (opener) opener.focus();
  }

  links.forEach(function (a, i) {
    a.addEventListener("click", function (e) { e.preventDefault(); open(i); });
  });
  lb.querySelector(".lb-close").addEventListener("click", close);
  lb.querySelector(".lb-prev").addEventListener("click", function () { show(cur - 1); });
  lb.querySelector(".lb-next").addEventListener("click", function () { show(cur + 1); });
  lb.addEventListener("click", function (e) { if (e.target === lb) close(); });
  // Salir de la pantalla completa con el botón atrás o Esc cierra el visor.
  ["fullscreenchange", "webkitfullscreenchange"].forEach(function (ev) {
    document.addEventListener(ev, function () {
      if (!lb.hidden && !(document.fullscreenElement || document.webkitFullscreenElement)) {
        lb.hidden = true;
        img.removeAttribute("src");
        document.documentElement.classList.remove("lb-open");
      }
    });
  });
  document.addEventListener("keydown", function (e) {
    if (lb.hidden) return;
    if (e.key === "Escape") close();
    else if (e.key === "ArrowLeft") show(cur - 1);
    else if (e.key === "ArrowRight") show(cur + 1);
  });
  var x0 = null;
  lb.addEventListener("touchstart", function (e) { x0 = e.touches[0].clientX; }, { passive: true });
  lb.addEventListener("touchend", function (e) {
    if (x0 === null) return;
    var dx = e.changedTouches[0].clientX - x0;
    x0 = null;
    if (Math.abs(dx) > 50) show(dx < 0 ? cur + 1 : cur - 1);
  });
})();
