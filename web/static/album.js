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
  }
  function close() {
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
