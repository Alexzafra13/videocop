(function () {
  "use strict";

  var root = document.getElementById("player");
  if (!root) return;
  var video = document.getElementById("video");
  var src = root.getAttribute("data-src");
  var wm = root.querySelector(".wm");
  var bigPlay = root.querySelector(".big-play");
  var btnPlay = root.querySelector(".ctl-play");
  var btnMute = root.querySelector(".ctl-mute");
  var btnFs = root.querySelector(".ctl-fs");
  var seek = root.querySelector(".seek");
  var volume = root.querySelector(".volume");
  var tCur = root.querySelector(".t-cur");
  var tDur = root.querySelector(".t-dur");
  var quality = root.querySelector(".quality");
  var errBox = root.querySelector(".player-error");
  var hls = null;
  var loaded = false;
  var seeking = false;

  // ---------- marca de agua ----------
  wm.textContent = root.getAttribute("data-wm");
  function moveWatermark() {
    var x = 4 + Math.random() * 62;
    var y = 6 + Math.random() * 70;
    wm.style.left = x + "%";
    wm.style.top = y + "%";
  }
  moveWatermark();
  setInterval(moveWatermark, 15000);

  // Si alguien borra la marca de agua desde las herramientas del navegador, se pausa el vídeo.
  if (window.MutationObserver) {
    new MutationObserver(function () {
      if (!root.contains(wm) || wm.textContent !== root.getAttribute("data-wm") ||
          getComputedStyle(wm).display === "none" || getComputedStyle(wm).visibility === "hidden" ||
          parseFloat(getComputedStyle(wm).opacity) < 0.1) {
        video.pause();
        if (!root.contains(wm)) root.appendChild(wm);
        wm.textContent = root.getAttribute("data-wm");
        wm.removeAttribute("class");
        wm.className = "wm";
      }
    }).observe(root, { childList: true, subtree: true, attributes: true, characterData: true });
  }

  // ---------- carga del vídeo ----------
  function showError(msg) {
    errBox.textContent = msg;
    errBox.hidden = false;
    root.classList.remove("waiting");
  }

  function load() {
    if (loaded) return;
    loaded = true;
    if (window.Hls && window.Hls.isSupported()) {
      hls = new window.Hls({
        enableWorker: true,
        capLevelToPlayerSize: true,
        startLevel: -1,
        maxBufferLength: 30
      });
      hls.on(window.Hls.Events.MANIFEST_PARSED, function (_, data) {
        buildQualityMenu(data.levels);
        video.play().catch(function () {});
      });
      hls.on(window.Hls.Events.ERROR, function (_, data) {
        if (!data.fatal) return;
        var code = data.response && data.response.code;
        if (code === 403 || code === 401) {
          showError("Tu sesión ha caducado o se ha abierto en otro dispositivo. Recarga la página para volver a entrar.");
          hls.destroy();
          return;
        }
        if (data.type === window.Hls.ErrorTypes.NETWORK_ERROR) {
          hls.startLoad();
        } else if (data.type === window.Hls.ErrorTypes.MEDIA_ERROR) {
          hls.recoverMediaError();
        } else {
          showError("No se puede reproducir el vídeo. Recarga la página.");
          hls.destroy();
        }
      });
      hls.loadSource(src);
      hls.attachMedia(video);
    } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
      // Safari en iPhone: reproducción HLS nativa.
      video.src = src;
      video.play().catch(function () {});
    } else {
      showError("Tu navegador no puede reproducir este vídeo. Prueba con Chrome, Firefox, Edge o Safari actualizados.");
    }
  }

  function buildQualityMenu(levels) {
    if (!levels || levels.length < 2) return;
    var opts = [{ v: -1, t: "Auto" }];
    levels.forEach(function (l, i) {
      var h = Math.min(l.height || 0, l.width || 0) || l.height;
      opts.push({ v: i, t: h ? h + "p" : "Nivel " + (i + 1) });
    });
    opts.sort(function (a, b) { return a.v === -1 ? -1 : b.v === -1 ? 1 : (levels[b.v].height || 0) - (levels[a.v].height || 0); });
    opts.forEach(function (o) {
      var el = document.createElement("option");
      el.value = String(o.v);
      el.textContent = o.t;
      quality.appendChild(el);
    });
    quality.hidden = false;
    quality.addEventListener("change", function () {
      hls.currentLevel = parseInt(quality.value, 10);
    });
  }

  // ---------- controles ----------
  function fmt(t) {
    if (!isFinite(t) || t < 0) t = 0;
    t = Math.floor(t);
    var h = Math.floor(t / 3600), m = Math.floor((t % 3600) / 60), s = t % 60;
    var ss = s < 10 ? "0" + s : "" + s;
    if (h > 0) return h + ":" + (m < 10 ? "0" + m : m) + ":" + ss;
    return m + ":" + ss;
  }

  function toggle() {
    if (!loaded) { root.classList.add("started", "waiting"); load(); return; }
    if (video.paused || video.ended) video.play().catch(function () {}); else video.pause();
  }

  bigPlay.addEventListener("click", toggle);
  btnPlay.addEventListener("click", toggle);
  video.addEventListener("click", toggle);
  video.addEventListener("dblclick", function () { toggleFullscreen(); });

  video.addEventListener("play", function () {
    root.classList.add("playing", "started");
    root.classList.remove("paused");
    btnPlay.setAttribute("aria-label", "Pausar");
  });
  video.addEventListener("pause", function () {
    root.classList.remove("playing");
    root.classList.add("paused");
    btnPlay.setAttribute("aria-label", "Reproducir");
  });
  video.addEventListener("waiting", function () { root.classList.add("waiting"); });
  ["playing", "canplay", "seeked", "pause"].forEach(function (ev) {
    video.addEventListener(ev, function () { root.classList.remove("waiting"); });
  });
  video.addEventListener("loadedmetadata", function () { tDur.textContent = fmt(video.duration); });
  video.addEventListener("timeupdate", function () {
    tCur.textContent = fmt(video.currentTime);
    if (!seeking && video.duration) seek.value = Math.round((video.currentTime / video.duration) * 1000);
  });

  seek.addEventListener("input", function () {
    seeking = true;
    if (video.duration) tCur.textContent = fmt((seek.value / 1000) * video.duration);
  });
  seek.addEventListener("change", function () {
    seeking = false;
    if (video.duration) video.currentTime = (seek.value / 1000) * video.duration;
  });

  function syncMute() {
    root.classList.toggle("muted", video.muted || video.volume === 0);
    btnMute.setAttribute("aria-label", video.muted ? "Activar sonido" : "Silenciar");
  }
  btnMute.addEventListener("click", function () { video.muted = !video.muted; });
  volume.addEventListener("input", function () {
    video.volume = parseFloat(volume.value);
    video.muted = video.volume === 0;
  });
  video.addEventListener("volumechange", function () {
    if (!video.muted) volume.value = video.volume;
    syncMute();
    try { localStorage.setItem("vol", String(video.volume)); } catch (e) {}
  });
  try {
    var v = parseFloat(localStorage.getItem("vol"));
    if (!isNaN(v)) { video.volume = v; volume.value = v; }
  } catch (e) {}

  // Pantalla completa del contenedor (no del <video>), para que la marca de agua siga visible.
  function isFs() { return document.fullscreenElement || document.webkitFullscreenElement; }
  function toggleFullscreen() {
    if (isFs()) {
      (document.exitFullscreen || document.webkitExitFullscreen).call(document);
    } else if (root.requestFullscreen) {
      root.requestFullscreen().catch(function () {});
    } else if (root.webkitRequestFullscreen) {
      root.webkitRequestFullscreen();
    } else if (video.webkitEnterFullscreen) {
      video.webkitEnterFullscreen(); // iPhone: solo permite pantalla completa nativa
    }
  }
  btnFs.addEventListener("click", toggleFullscreen);

  // Oculta los controles tras unos segundos sin mover el ratón.
  var idleTimer;
  function wake() {
    root.classList.remove("idle");
    clearTimeout(idleTimer);
    idleTimer = setTimeout(function () { root.classList.add("idle"); }, 2500);
  }
  root.addEventListener("mousemove", wake);
  root.addEventListener("touchstart", wake, { passive: true });
  root.addEventListener("keydown", wake);

  // Atajos de teclado (solo con el foco fuera de campos de texto).
  document.addEventListener("keydown", function (e) {
    var tag = (e.target.tagName || "").toLowerCase();
    if (tag === "input" && e.target.type !== "range" || tag === "textarea" || tag === "select" || e.metaKey || e.ctrlKey || e.altKey) return;
    switch (e.key) {
      case " ": case "k": e.preventDefault(); toggle(); break;
      case "f": toggleFullscreen(); break;
      case "m": video.muted = !video.muted; break;
      case "ArrowRight": if (loaded) { e.preventDefault(); video.currentTime = Math.min(video.duration || 0, video.currentTime + 5); } break;
      case "ArrowLeft": if (loaded) { e.preventDefault(); video.currentTime = Math.max(0, video.currentTime - 5); } break;
      default: return;
    }
    wake();
  });

  // Sin menú contextual (no ofrece «Guardar vídeo como…»).
  root.addEventListener("contextmenu", function (e) { e.preventDefault(); });
})();
