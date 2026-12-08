(function () {
  "use strict";

  var root = document.getElementById("player");
  if (!root) return;
  var video = document.getElementById("video");
  var src = root.getAttribute("data-src");
  var wmText = root.getAttribute("data-wm");
  var wm = root.querySelector(".wm");
  var wmGrid = root.querySelector(".wm-grid");
  var bigPlay = root.querySelector(".big-play");
  var btnPlay = root.querySelector(".ctl-play");
  var btnMute = root.querySelector(".ctl-mute");
  var btnFs = root.querySelector(".ctl-fs");
  var seekbar = root.querySelector(".seekbar");
  var seek = root.querySelector(".seek");
  var fill = root.querySelector(".seek-fill");
  var buf = root.querySelector(".seek-buf");
  var volume = root.querySelector(".volume");
  var tCur = root.querySelector(".t-cur");
  var tDur = root.querySelector(".t-dur");
  var qWrap = root.querySelector(".quality-wrap");
  var quality = root.querySelector(".quality");
  var errBox = root.querySelector(".player-error");
  var tapL = root.querySelector(".tap-left");
  var tapR = root.querySelector(".tap-right");
  var hls = null;
  var loaded = false;
  var seeking = false;
  var videoKey = "pos:" + src;

  var coarse = window.matchMedia && window.matchMedia("(pointer: coarse)").matches;
  if (coarse) root.classList.add("touch");
  root.addEventListener("touchstart", function () { root.classList.add("touch"); }, { passive: true, once: true });

  // ---------- marca de agua ----------
  // Lleva el teléfono del suscriptor (o su usuario si no tiene) y un código de sesión.
  //  - Etiqueta discreta: aparece unos segundos, desaparece y vuelve en otro sitio.
  //    Al no saber dónde saldrá, es difícil de recortar o difuminar.
  //  - Mosaico casi invisible por toda la imagen, siempre presente.
  var WM_ON = 7000;               // tiempo visible
  var WM_OFF_MIN = 18000, WM_OFF_MAX = 35000; // tiempo oculta
  var wmShown = false, wmShownAt = 0;

  function fillGrid() {
    wmGrid.textContent = "";
    for (var i = 0; i < 48; i++) {
      var s = document.createElement("span");
      s.textContent = wmText;
      wmGrid.appendChild(s);
    }
  }
  function placeWatermark() {
    wm.style.left = (4 + Math.random() * 56) + "%";
    wm.style.top = (6 + Math.random() * 74) + "%";
  }
  function showWatermark() {
    placeWatermark();
    wmShown = true; wmShownAt = Date.now();
    wm.classList.remove("wm-hide");
    setTimeout(hideWatermark, WM_ON);
  }
  function hideWatermark() {
    wmShown = false;
    wm.classList.add("wm-hide");
    setTimeout(showWatermark, WM_OFF_MIN + Math.random() * (WM_OFF_MAX - WM_OFF_MIN));
  }
  wm.textContent = wmText;
  fillGrid();
  showWatermark();

  // Si alguien borra u oculta la marca de agua con las herramientas del navegador, se pausa el vídeo.
  function wmBroken() {
    // Con la pantalla de protección puesta todo está oculto a propósito.
    if (document.documentElement.classList.contains("shielded")) return false;
    if (!root.contains(wm) || !root.contains(wmGrid) || wm.textContent !== wmText || wmGrid.childNodes.length < 48) return true;
    var a = getComputedStyle(wm), b = getComputedStyle(wmGrid);
    if (a.display === "none" || a.visibility === "hidden" || b.display === "none" || b.visibility === "hidden" ||
        parseFloat(b.opacity) < 0.03 || parseFloat(a.fontSize) < 9 || parseFloat(b.fontSize) < 9) return true;
    // La etiqueta solo tiene que verse cuando le toca (tras el fundido de entrada).
    return wmShown && Date.now() - wmShownAt > 1200 && parseFloat(a.opacity) < 0.1;
  }
  var wmObserver = null;
  var tamperMsg = "Se ha detectado una modificación en la página. Desactiva las extensiones que alteran el contenido y recarga.";
  function repairWatermark() {
    if (!wmBroken()) {
      if (errBox.textContent === tamperMsg && !errBox.hidden) errBox.hidden = true;
      return;
    }
    video.pause();
    // Sin observar mientras se repara: si no, los propios cambios dispararían otra reparación.
    if (wmObserver) wmObserver.disconnect();
    if (!root.contains(wm)) root.appendChild(wm);
    if (!root.contains(wmGrid)) root.appendChild(wmGrid);
    wm.className = wmShown ? "wm" : "wm wm-hide"; wm.removeAttribute("style"); wm.textContent = wmText;
    wmGrid.className = "wm-grid"; wmGrid.removeAttribute("style");
    if (wmGrid.childNodes.length < 48) fillGrid();
    placeWatermark();
    // Si sigue rota (por una regla CSS añadida desde fuera), el vídeo queda bloqueado.
    if (wmBroken() && errBox.textContent !== tamperMsg) { errBox.textContent = tamperMsg; errBox.hidden = false; }
    if (wmObserver) { wmObserver.takeRecords(); observeWatermark(); }
  }
  function observeWatermark() {
    wmObserver.observe(root, { childList: true, subtree: true, attributes: true, characterData: true });
  }
  if (window.MutationObserver) {
    wmObserver = new MutationObserver(repairWatermark);
    observeWatermark();
  }
  // También cada 2 s: detecta reglas CSS añadidas desde las herramientas, que no cambian el reproductor.
  setInterval(repairWatermark, 2000);
  // No deja reproducir con la marca de agua rota.
  video.addEventListener("play", function () { if (wmBroken()) { video.pause(); repairWatermark(); } });

  // ---------- carga del vídeo ----------
  function showError(msg) {
    errBox.textContent = msg;
    errBox.hidden = false;
    root.classList.remove("waiting");
  }

  // Por dónde iba: lo guarda el servidor (sirve en otro dispositivo) y este navegador.
  var serverPos = parseFloat(root.getAttribute("data-resume") || "0") || 0;
  var csrf = root.getAttribute("data-csrf") || "";
  var progressURL = "/v/" + (src.split("/")[2] || "") + "/progreso";
  var lastSent = -1;
  function sendProgress(beacon) {
    if (!csrf || !video.duration) return;
    var pos = video.ended ? 0 : Math.floor(video.currentTime);
    if (pos === lastSent) return;
    lastSent = pos;
    var body = new FormData();
    body.append("csrf", csrf);
    body.append("pos", String(pos));
    if (beacon && navigator.sendBeacon) { navigator.sendBeacon(progressURL, body); return; }
    try { fetch(progressURL, { method: "POST", body: body, credentials: "same-origin", keepalive: true }).catch(function () {}); } catch (e) {}
  }
  setInterval(function () { if (!video.paused) sendProgress(false); }, 15000);
  video.addEventListener("pause", function () { sendProgress(false); });
  video.addEventListener("ended", function () { sendProgress(false); });
  window.addEventListener("pagehide", function () { sendProgress(true); });
  document.addEventListener("visibilitychange", function () { if (document.hidden) sendProgress(true); });

  function resume() {
    try {
      var t = serverPos || parseFloat(localStorage.getItem(videoKey));
      if (t > 10 && video.duration && t < video.duration - 15) video.currentTime = t;
    } catch (e) {}
  }

  // Ticket de reproducción: el servidor solo entrega el vídeo a quien lo lleva, y
  // la clave llega enmascarada; aquí se le quita la máscara.
  var ticket = root.getAttribute("data-pt") || "";
  var mask = (function (pk) {
    try {
      var b = atob(pk.replace(/-/g, "+").replace(/_/g, "/"));
      var t = atob(ticket.replace(/-/g, "+").replace(/_/g, "/"));
      var m = new Uint8Array(16);
      for (var i = 0; i < 16; i++) m[i] = b.charCodeAt(i) ^ t.charCodeAt(15 - i);
      return m;
    } catch (e) { return null; }
  })(root.getAttribute("data-pk") || "");
  root.removeAttribute("data-pk");

  function ticketLoader() {
    var Base = window.Hls.DefaultConfig.loader;
    return class extends Base {
      load(context, config, callbacks) {
        if (mask && /\/key\//.test(context.url)) {
          var ok = callbacks.onSuccess;
          callbacks = Object.assign({}, callbacks, {
            onSuccess: function (resp, stats, ctx, nd) {
              var d = new Uint8Array(resp.data.slice(0));
              for (var i = 0; i < d.length; i++) d[i] ^= mask[i % 16];
              resp.data = d.buffer;
              ok(resp, stats, ctx, nd);
            }
          });
        }
        super.load(context, config, callbacks);
      }
    };
  }

  function reloadKeepingPlace() {
    try { localStorage.setItem(videoKey, String(video.currentTime || 0)); } catch (e) {}
    location.reload();
  }

  function load() {
    if (loaded) return;
    loaded = true;
    if (window.Hls && window.Hls.isSupported()) {
      hls = new window.Hls({
        loader: ticketLoader(),
        xhrSetup: function (xhr, url) {
          xhr.open("GET", url, true);
          xhr.setRequestHeader("X-Play-Ticket", ticket);
        },
        enableWorker: true,
        capLevelToPlayerSize: true,
        startLevel: -1,
        maxBufferLength: 30,
        maxMaxBufferLength: 60
      });
      hls.on(window.Hls.Events.MANIFEST_PARSED, function (_, data) {
        buildQualityMenu(data.levels);
        video.play().catch(function () {});
      });
      hls.on(window.Hls.Events.ERROR, function (_, data) {
        if (!data.fatal) return;
        var code = data.response && data.response.code;
        if (code === 412) {
          // El ticket ha caducado (página abierta mucho rato o servidor reiniciado).
          hls.destroy();
          reloadKeepingPlace();
          return;
        }
        if (code === 403 || code === 401) {
          showError("Tu sesión ha finalizado o se ha iniciado en otro dispositivo. Recarga la página para continuar.");
          hls.destroy();
          return;
        }
        if (data.type === window.Hls.ErrorTypes.NETWORK_ERROR) {
          setTimeout(function () { hls.startLoad(); }, code === 429 ? 2500 : 1000);
        } else if (data.type === window.Hls.ErrorTypes.MEDIA_ERROR) {
          hls.recoverMediaError();
        } else {
          showError("No ha sido posible reproducir el vídeo. Recarga la página.");
          hls.destroy();
        }
      });
      hls.loadSource(src);
      hls.attachMedia(video);
    } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
      // Safari en iPhone antiguos: reproducción HLS nativa (el ticket va en la dirección).
      video.src = src + "?t=" + encodeURIComponent(ticket);
      video.play().catch(function () {});
    } else {
      showError("Tu navegador no es compatible con este vídeo. Usa una versión actualizada de Chrome, Safari, Firefox o Edge.");
    }
  }

  function buildQualityMenu(levels) {
    if (!levels || levels.length < 2) return;
    var opts = [{ v: -1, t: "Auto" }];
    levels.forEach(function (l, i) {
      var h = Math.min(l.height || 0, l.width || 0) || l.height;
      opts.push({ v: i, t: h ? h + "p" : "Nivel " + (i + 1), h: h || 0 });
    });
    opts.sort(function (a, b) { return a.v === -1 ? -1 : b.v === -1 ? 1 : b.h - a.h; });
    opts.forEach(function (o) {
      var el = document.createElement("option");
      el.value = String(o.v);
      el.textContent = o.t;
      quality.appendChild(el);
    });
    qWrap.hidden = false;
    quality.addEventListener("change", function () {
      hls.currentLevel = parseInt(quality.value, 10);
    });
  }

  // ---------- reproducción ----------
  function fmt(t) {
    if (!isFinite(t) || t < 0) t = 0;
    t = Math.floor(t);
    var h = Math.floor(t / 3600), m = Math.floor((t % 3600) / 60), s = t % 60;
    var ss = s < 10 ? "0" + s : "" + s;
    if (h > 0) return h + ":" + (m < 10 ? "0" + m : m) + ":" + ss;
    return m + ":" + ss;
  }

  function start() {
    root.classList.add("started", "waiting");
    load();
  }
  function toggle() {
    if (!loaded) { start(); return; }
    if (video.paused || video.ended) video.play().catch(function () {}); else video.pause();
  }
  function skip(sec) {
    if (!loaded || !video.duration) return;
    video.currentTime = Math.max(0, Math.min(video.duration - 0.5, video.currentTime + sec));
    wake();
  }

  bigPlay.addEventListener("click", function (e) { e.stopPropagation(); toggle(); wake(); });
  btnPlay.addEventListener("click", function (e) { e.stopPropagation(); toggle(); });
  root.querySelectorAll("[data-skip]").forEach(function (b) {
    b.addEventListener("click", function (e) { e.stopPropagation(); skip(parseInt(b.getAttribute("data-skip"), 10)); });
  });

  video.addEventListener("play", function () {
    root.classList.add("playing", "started");
    root.classList.remove("paused");
    btnPlay.setAttribute("aria-label", "Pausar");
    bigPlay.setAttribute("aria-label", "Pausar");
    wake();
  });
  video.addEventListener("pause", function () {
    root.classList.remove("playing", "idle");
    root.classList.add("paused");
    btnPlay.setAttribute("aria-label", "Reproducir");
    bigPlay.setAttribute("aria-label", "Reproducir");
    savePos();
  });
  video.addEventListener("waiting", function () { root.classList.add("waiting"); });
  ["playing", "canplay", "seeked", "pause"].forEach(function (ev) {
    video.addEventListener(ev, function () { root.classList.remove("waiting"); });
  });
  video.addEventListener("loadedmetadata", function () { tDur.textContent = fmt(video.duration); resume(); });
  video.addEventListener("ended", function () {
    try { localStorage.removeItem(videoKey); } catch (e) {}
  });

  function paint() {
    var d = video.duration;
    if (!d) return;
    var p = seeking ? seek.value / 10 : (video.currentTime / d) * 100;
    fill.style.width = p + "%";
    var b = video.buffered, end = 0;
    for (var i = 0; i < b.length; i++) {
      if (b.start(i) <= video.currentTime + 0.5) end = Math.max(end, b.end(i));
    }
    buf.style.width = Math.min(100, (end / d) * 100) + "%";
  }
  video.addEventListener("timeupdate", function () {
    tCur.textContent = fmt(video.currentTime);
    if (!seeking && video.duration) seek.value = Math.round((video.currentTime / video.duration) * 1000);
    paint();
  });
  video.addEventListener("progress", paint);

  var lastSave = 0;
  function savePos() {
    try { if (video.currentTime > 10) localStorage.setItem(videoKey, String(Math.floor(video.currentTime))); } catch (e) {}
  }
  video.addEventListener("timeupdate", function () {
    var now = Date.now();
    if (now - lastSave > 5000) { lastSave = now; savePos(); }
  });

  seek.addEventListener("input", function () {
    seeking = true;
    seekbar.classList.add("active");
    if (video.duration) tCur.textContent = fmt((seek.value / 1000) * video.duration);
    paint();
    wake();
  });
  seek.addEventListener("change", function () {
    seeking = false;
    seekbar.classList.remove("active");
    if (video.duration) video.currentTime = (seek.value / 1000) * video.duration;
  });
  ["pointerdown", "touchstart"].forEach(function (ev) {
    seek.addEventListener(ev, function (e) { e.stopPropagation(); }, { passive: true });
  });
  // Con el reproductor girado, la barra se arrastra de abajo arriba: se calcula aquí.
  function rotSeek(e) {
    if (!root.classList.contains("fs-rot")) return false;
    var t = e.touches && e.touches[0] || e.changedTouches && e.changedTouches[0];
    if (!t) return false;
    var r = seek.getBoundingClientRect();
    var f = Math.min(1, Math.max(0, (r.bottom - t.clientY) / r.height));
    seek.value = Math.round(f * 1000);
    return true;
  }
  seek.addEventListener("touchstart", function (e) {
    if (rotSeek(e)) { e.preventDefault(); seek.dispatchEvent(new Event("input")); }
  }, { passive: false });
  seek.addEventListener("touchmove", function (e) {
    if (rotSeek(e)) { e.preventDefault(); seek.dispatchEvent(new Event("input")); }
  }, { passive: false });
  seek.addEventListener("touchend", function (e) {
    if (rotSeek(e)) { e.preventDefault(); seek.dispatchEvent(new Event("change")); }
  }, { passive: false });

  // ---------- volumen ----------
  function syncMute() {
    root.classList.toggle("muted", video.muted || video.volume === 0);
    btnMute.setAttribute("aria-label", video.muted ? "Activar sonido" : "Silenciar");
  }
  btnMute.addEventListener("click", function (e) { e.stopPropagation(); video.muted = !video.muted; });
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

  // ---------- pantalla completa ----------
  // Siempre del contenedor (no del <video>) para que la marca de agua se vea. En iPhone,
  // que solo deja poner a pantalla completa el <video> nativo, se usa una propia.
  var nativeFs = !!(root.requestFullscreen || root.webkitRequestFullscreen);
  function fsEl() { return document.fullscreenElement || document.webkitFullscreenElement; }
  function isFs() { return !!fsEl() || root.classList.contains("pseudo-fs"); }
  function syncFs() {
    var on = isFs();
    root.classList.toggle("is-fs", on);
    btnFs.setAttribute("aria-label", on ? "Salir de pantalla completa" : "Pantalla completa");
  }
  var standalone = (window.matchMedia && window.matchMedia("(display-mode: standalone)").matches) || navigator.standalone === true;
  var iosNative = root.getAttribute("data-iosfs") === "1" && !!video.webkitEnterFullscreen;
  // Pantalla completa propia en vertical con un vídeo horizontal: se gira el
  // reproductor para que ocupe toda la pantalla, como en las apps de vídeo.
  function syncRotate() {
    var rot = root.classList.contains("pseudo-fs") && window.innerHeight > window.innerWidth &&
      video.videoWidth > video.videoHeight;
    root.classList.toggle("fs-rot", rot);
  }
  window.addEventListener("resize", syncRotate);
  window.addEventListener("orientationchange", function () { setTimeout(syncRotate, 250); });
  video.addEventListener("loadedmetadata", syncRotate);
  function fsTip() {
    // En Safari del iPhone las barras del navegador no se pueden ocultar: se explica
    // una vez cómo instalar la web como app, que se abre sin ellas.
    if (standalone || !/iPhone|iPod/.test(navigator.userAgent)) return;
    var n = 0;
    try { n = parseInt(localStorage.getItem("fsTip") || "0", 10) || 0; } catch (e) {}
    if (n >= 3) return;
    try { localStorage.setItem("fsTip", String(n + 1)); } catch (e) {}
    var tip = root.querySelector(".fs-tip");
    if (!tip) return;
    tip.hidden = false;
    setTimeout(function () { tip.hidden = true; }, 7000);
  }
  function enterFs() {
    if (!nativeFs && iosNative) {
      try { video.webkitEnterFullscreen(); return; } catch (e) {}
    }
    if (nativeFs) {
      var p = root.requestFullscreen ? root.requestFullscreen({ navigationUI: "hide" }) : root.webkitRequestFullscreen();
      var lock = function () {
        // En el móvil, los vídeos horizontales giran la pantalla solos.
        if (root.classList.contains("touch") && screen.orientation && screen.orientation.lock && video.videoWidth >= video.videoHeight) {
          screen.orientation.lock("landscape").catch(function () {});
        }
      };
      if (p && p.then) p.then(lock).catch(function () {}); else lock();
    } else {
      root.classList.add("pseudo-fs");
      document.documentElement.classList.add("no-scroll");
      syncFs();
      syncRotate();
      fsTip();
    }
  }
  function exitFs() {
    if (fsEl()) {
      (document.exitFullscreen || document.webkitExitFullscreen).call(document);
      try { screen.orientation.unlock(); } catch (e) {}
    }
    root.classList.remove("pseudo-fs");
    root.classList.remove("fs-rot");
    document.documentElement.classList.remove("no-scroll");
    syncFs();
  }
  function toggleFullscreen() { if (isFs()) exitFs(); else enterFs(); }
  btnFs.addEventListener("click", function (e) { e.stopPropagation(); toggleFullscreen(); });
  document.addEventListener("fullscreenchange", syncFs);
  document.addEventListener("webkitfullscreenchange", syncFs);
  // Nunca la pantalla completa nativa del <video> (en iOS ocultaría la marca de agua).
  video.addEventListener("webkitbeginfullscreen", function () {
    if (iosNative) return; // el administrador ha elegido la del sistema
    try { video.webkitExitFullscreen(); } catch (e) {}
    enterFs();
  });

  // ---------- controles visibles / ocultos ----------
  var idleTimer;
  function wake() {
    root.classList.remove("idle");
    clearTimeout(idleTimer);
    idleTimer = setTimeout(function () {
      if (!video.paused && !seeking) root.classList.add("idle");
    }, root.classList.contains("touch") ? 3200 : 2500);
  }
  root.addEventListener("mousemove", function () { if (!root.classList.contains("touch")) wake(); });
  root.addEventListener("keydown", wake);

  function flash(zone) {
    zone.classList.remove("flash");
    void zone.offsetWidth;
    zone.classList.add("flash");
  }

  // Ratón: clic = reproducir/pausar, doble clic = pantalla completa.
  // Táctil: toque = mostrar/ocultar controles, doble toque a un lado = ±10 s.
  var lastTap = 0, lastSide = "", tapTimer;
  root.addEventListener("click", function (e) {
    if (e.target.closest(".controls, .center-controls button, .player-error")) return;
    if (!loaded) { start(); return; }
    if (!root.classList.contains("touch")) { toggle(); wake(); return; }

    var rect = root.getBoundingClientRect();
    var x = root.classList.contains("fs-rot") ? (rect.bottom - e.clientY) / rect.height : (e.clientX - rect.left) / rect.width;
    var side = x < 0.38 ? "l" : x > 0.62 ? "r" : "c";
    var now = Date.now();
    if (side !== "c" && side === lastSide && now - lastTap < 320) {
      clearTimeout(tapTimer);
      skip(side === "l" ? -10 : 10);
      flash(side === "l" ? tapL : tapR);
      lastTap = now;
      return;
    }
    lastTap = now; lastSide = side;
    clearTimeout(tapTimer);
    tapTimer = setTimeout(function () {
      if (root.classList.contains("idle") || video.paused) wake();
      else { root.classList.add("idle"); clearTimeout(idleTimer); }
    }, side === "c" ? 0 : 260);
  });
  root.addEventListener("dblclick", function (e) {
    if (root.classList.contains("touch") || e.target.closest(".controls")) return;
    toggleFullscreen();
  });

  // ---------- teclado ----------
  document.addEventListener("keydown", function (e) {
    var tag = (e.target.tagName || "").toLowerCase();
    if (tag === "input" && e.target.type !== "range" || tag === "textarea" || tag === "select" || e.metaKey || e.ctrlKey || e.altKey) return;
    switch (e.key) {
      case " ": case "k": e.preventDefault(); toggle(); break;
      case "f": toggleFullscreen(); break;
      case "Escape": if (root.classList.contains("pseudo-fs")) exitFs(); break;
      case "m": video.muted = !video.muted; break;
      case "ArrowRight": case "l": e.preventDefault(); skip(e.key === "l" ? 10 : 5); break;
      case "ArrowLeft": case "j": e.preventDefault(); skip(e.key === "j" ? -10 : -5); break;
      default: return;
    }
    wake();
  });

  root.addEventListener("contextmenu", function (e) { e.preventDefault(); });
  window.addEventListener("pagehide", savePos);
})();
