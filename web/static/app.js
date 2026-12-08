(function () {
  "use strict";

  // Confirmación antes de acciones destructivas.
  document.querySelectorAll("form[data-confirm]").forEach(function (form) {
    form.addEventListener("submit", function (e) {
      if (!window.confirm(form.getAttribute("data-confirm"))) e.preventDefault();
    });
  });

  // Botón «Volver»: vuelve atrás si se llegó desde la propia web.
  document.querySelectorAll("[data-back]").forEach(function (el) {
    el.addEventListener("click", function (e) {
      var ref = document.referrer;
      if (window.history.length > 1 && ref && ref.indexOf(window.location.origin) === 0) {
        e.preventDefault();
        window.history.back();
      }
    });
  });

  // Mostrar u ocultar la contraseña.
  document.querySelectorAll("[data-toggle-pw]").forEach(function (btn) {
    var input = document.querySelector(btn.getAttribute("data-toggle-pw"));
    if (!input) return;
    btn.addEventListener("click", function () {
      var show = input.type === "password";
      input.type = show ? "text" : "password";
      btn.setAttribute("aria-pressed", show ? "true" : "false");
      btn.setAttribute("aria-label", show ? "Ocultar contraseña" : "Mostrar contraseña");
      input.focus();
    });
  });

  // Copiar credenciales.
  document.querySelectorAll("[data-copy]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var target = document.querySelector(btn.getAttribute("data-copy"));
      if (!target) return;
      var label = btn.querySelector("span") || btn;
      var done = function () {
        var old = label.textContent;
        label.textContent = "Copiado";
        setTimeout(function () { label.textContent = old; }, 1600);
      };
      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(target.textContent).then(done);
      } else {
        var range = document.createRange();
        range.selectNodeContents(target);
        var sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
        try { document.execCommand("copy"); done(); } catch (e) { /* se puede copiar a mano */ }
      }
    });
  });

  // Hojas y menús: solo uno abierto; se cierran al pulsar fuera, con Escape o al volver atrás.
  var sheets = document.querySelectorAll("details.sheet");
  function closeAll(except) {
    sheets.forEach(function (d) { if (d !== except) d.open = false; });
  }
  sheets.forEach(function (d) {
    d.addEventListener("toggle", function () {
      if (!d.open) return;
      closeAll(d);
      var first = d.querySelector(".sheet-form .sheet-panel input:not([type=hidden]):not([type=radio]):not([type=file])");
      if (first && d.classList.contains("sheet-form") && window.matchMedia("(hover: hover)").matches) first.focus();
    });
  });
  document.addEventListener("click", function (e) {
    document.querySelectorAll("details.sheet[open]").forEach(function (d) {
      var panel = d.querySelector(".sheet-panel");
      if (panel && !panel.contains(e.target) && !d.querySelector("summary").contains(e.target)) d.open = false;
    });
  });
  // El fondo oscuro de la hoja es parte del <summary>: al tocarlo se cierra sola.
  document.addEventListener("keydown", function (e) {
    if (e.key !== "Escape") return;
    document.querySelectorAll("details.sheet[open]").forEach(function (d) {
      d.open = false;
      d.querySelector("summary").focus();
    });
  });

  // Pestaña activa del panel según la sección visible.
  var tabs = document.querySelectorAll(".tabbar .tab");
  var sections = document.querySelectorAll(".admin .section[id]");
  if (tabs.length && sections.length && window.IntersectionObserver) {
    var io = new IntersectionObserver(function (entries) {
      entries.forEach(function (en) {
        if (!en.isIntersecting) return;
        tabs.forEach(function (t) {
          t.classList.toggle("on", t.getAttribute("href") === "/admin#" + en.target.id);
        });
      });
    }, { rootMargin: "-40% 0px -55% 0px" });
    sections.forEach(function (s) { io.observe(s); });
  }

  // Subida de vídeos con barra de progreso: uno o varios, de uno en uno.
  var form = document.getElementById("upload-form");
  function sizeText(n) {
    return n / 1073741824 >= 1 ? (n / 1073741824).toFixed(1) + " GB" : Math.max(1, Math.round(n / 1048576)) + " MB";
  }
  if (form) {
    var fileInput = form.querySelector("input[type=file]");
    var drop = form.querySelector(".drop");
    var titleField = form.querySelector("[data-single]");
    fileInput.addEventListener("change", function () {
      var fs = fileInput.files;
      if (!fs || !fs.length) return;
      drop.classList.add("has-file");
      var total = 0;
      for (var i = 0; i < fs.length; i++) total += fs[i].size;
      drop.querySelector(".drop-title").textContent = fs.length === 1 ? fs[0].name : fs.length + " vídeos";
      drop.querySelector(".drop-name").textContent = sizeText(total) + " · toca para cambiar" + (fs.length > 1 ? " · el título será el nombre de cada archivo" : "");
      if (titleField) titleField.hidden = fs.length > 1;
    });
  }
  if (form && window.FormData && window.XMLHttpRequest) {
    var box = form.querySelector(".upload-progress");
    var bar = box.querySelector("progress");
    var label = box.querySelector(".upload-progress-text");
    var errBox = form.querySelector(".upload-error");
    var submit = form.querySelector("button[type=submit]");
    var uploading = false;

    window.addEventListener("beforeunload", function (e) {
      if (uploading) { e.preventDefault(); e.returnValue = ""; }
    });

    form.addEventListener("submit", function (e) {
      e.preventDefault();
      if (uploading) return;
      var input = form.querySelector("input[type=file]");
      var files = Array.prototype.slice.call(input.files || []);
      if (!files.length) { input.focus(); return; }
      var done = 0, failed = [], lastRedirect = "";

      function fail(msg) {
        errBox.textContent = msg;
        errBox.hidden = false;
      }
      function finish() {
        uploading = false;
        submit.disabled = false;
        submit.textContent = "Subir";
        if (failed.length) {
          box.hidden = true;
          fail((done ? done + " subido(s). " : "") + "No se pudo subir: " + failed.join("; "));
          if (!done) return;
        }
        if (lastRedirect) {
          var parts = lastRedirect.split("#");
          var go = function () { window.location.href = parts[0] + "&t=" + Date.now() + (parts[1] ? "#" + parts[1] : ""); };
          if (failed.length) setTimeout(go, 4000); else go();
        }
      }
      function next(i) {
        if (i >= files.length) { finish(); return; }
        var f = files[i];
        var fd = new FormData();
        fd.append("csrf", form.getAttribute("data-csrf"));
        if (files.length === 1) {
          fd.append("title", form.querySelector("[name=title]").value);
          fd.append("description", form.querySelector("[name=description]").value);
        }
        fd.append("file", f, f.name);
        var xhr = new XMLHttpRequest();
        xhr.open("POST", form.action);
        xhr.setRequestHeader("X-Requested-With", "fetch");
        xhr.setRequestHeader("X-CSRF-Token", form.getAttribute("data-csrf"));
        xhr.responseType = "json";
        var prefix = files.length > 1 ? (i + 1) + " de " + files.length + " · " : "";
        xhr.upload.addEventListener("progress", function (ev) {
          if (!ev.lengthComputable) return;
          var pct = Math.floor((ev.loaded / ev.total) * 100);
          bar.value = pct;
          label.textContent = prefix + (pct < 100 ? pct + " %" : "Guardando…");
        });
        xhr.addEventListener("load", function () {
          var res = xhr.response || {};
          if (xhr.status >= 200 && xhr.status < 300 && res.redirect) {
            done++;
            lastRedirect = res.redirect;
          } else {
            failed.push(f.name + " (" + (res.error || "código " + xhr.status) + ")");
          }
          next(i + 1);
        });
        xhr.addEventListener("error", function () {
          failed.push(f.name + " (se perdió la conexión)");
          next(i + 1);
        });
        bar.value = 0;
        label.textContent = prefix + "0 %";
        xhr.send(fd);
      }

      errBox.hidden = true;
      box.hidden = false;
      submit.disabled = true;
      submit.textContent = "Subiendo… no cierres esta página";
      uploading = true;
      next(0);
    });
  }

  // Progreso de conversión en el panel.
  var pending = document.querySelectorAll('[data-status="queued"], [data-status="processing"]');
  if (pending.length) {
    var poll = function () {
      fetch("/admin/api/videos", { credentials: "same-origin", cache: "no-store" })
        .then(function (r) { return r.ok ? r.json() : Promise.reject(); })
        .then(function (list) {
          var reload = false;
          list.forEach(function (v) {
            var row = document.querySelector('[data-video="' + v.id + '"]');
            if (!row) return;
            if (row.getAttribute("data-status") !== v.status) { reload = true; return; }
            if (v.status === "processing") {
              var p = row.querySelector("progress");
              var t = row.querySelector(".pct");
              if (p) p.value = v.progress;
              if (t) t.textContent = "Procesando " + v.progress + " %";
            }
          });
          // No recarga si hay un formulario abierto, para no perder lo escrito.
          if (reload && !document.querySelector("details[open]")) window.location.reload();
          else setTimeout(poll, reload ? 5000 : 3000);
        })
        .catch(function () { setTimeout(poll, 10000); });
    };
    setTimeout(poll, 3000);
  }

  // Instalar la web como app: se abre a pantalla completa, sin las barras del navegador.
  (function () {
    var box = document.querySelector("[data-install]");
    if (!box) return;
    var standalone = (window.matchMedia && window.matchMedia("(display-mode: standalone)").matches) || navigator.standalone === true;
    if (standalone) return;
    var btn = box.querySelector("[data-install-btn]");
    var steps = box.querySelector("[data-install-steps]");
    var ua = navigator.userAgent;
    var ios = /iPhone|iPad|iPod/.test(ua) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    var deferred = null;
    window.addEventListener("beforeinstallprompt", function (e) { e.preventDefault(); deferred = e; });
    window.addEventListener("appinstalled", function () { box.hidden = true; });
    box.hidden = false;
    btn.addEventListener("click", function () {
      if (deferred) {
        deferred.prompt();
        deferred = null;
        return;
      }
      if (ios) {
        steps.innerHTML = /CriOS|FxiOS|EdgiOS/.test(ua)
          ? 'Abre esta web en <strong>Safari</strong>, toca <svg class="i" aria-hidden="true"><use href="#i-share"/></svg> <strong>Compartir</strong> y después <strong>Añadir a pantalla de inicio</strong>.'
          : 'Toca <svg class="i" aria-hidden="true"><use href="#i-share"/></svg> <strong>Compartir</strong> (abajo, o arriba en iPad) y después <strong>Añadir a pantalla de inicio</strong>. Se abrirá como una app, sin barras.';
      } else {
        steps.innerHTML = 'Abre el menú <strong>⋮</strong> del navegador y elige <strong>Instalar aplicación</strong> o <strong>Añadir a pantalla de inicio</strong>.';
      }
      steps.hidden = !steps.hidden;
    });
  })();

  // Avisos de contenido nuevo (Web Push). En iPhone solo funcionan con la web instalada.
  (function () {
    var box = document.querySelector("[data-push]");
    if (!box) return;
    var btn = box.querySelector("[data-push-btn]");
    var label = box.querySelector("[data-push-label]");
    var msg = box.querySelector("[data-push-msg]");
    var ios = /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    var standalone = (window.matchMedia && window.matchMedia("(display-mode: standalone)").matches) || navigator.standalone === true;
    var supported = "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
    var say = function (text) { msg.textContent = text; msg.hidden = !text; };
    if (!supported) {
      if (ios && !standalone) {
        box.hidden = false;
        btn.hidden = true;
        say("Para recibir avisos de los vídeos nuevos en el iPhone, primero instala la app (abajo).");
      }
      return;
    }
    box.hidden = false;
    var on = false;
    var paint = function () {
      label.textContent = on ? "Avisos activados · desactivar" : "Avisarme de los vídeos nuevos";
      btn.classList.toggle("is-on", on);
      btn.setAttribute("aria-pressed", on ? "true" : "false");
    };
    var post = function (url, sub) {
      var f = new FormData();
      f.append("csrf", box.dataset.csrf);
      f.append("endpoint", sub.endpoint);
      if (sub.toJSON) {
        var k = sub.toJSON().keys || {};
        f.append("p256dh", k.p256dh || "");
        f.append("auth", k.auth || "");
      }
      return fetch(url, { method: "POST", body: f, credentials: "same-origin" }).then(function (r) { if (!r.ok) throw new Error(); });
    };
    var b64 = function (s) {
      s = s.replace(/-/g, "+").replace(/_/g, "/");
      while (s.length % 4) s += "=";
      var raw = atob(s), out = new Uint8Array(raw.length);
      for (var i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
      return out;
    };
    navigator.serviceWorker.getRegistration("/").then(function (reg) {
      return reg ? reg.pushManager.getSubscription() : null;
    }).then(function (sub) {
      on = !!sub && Notification.permission === "granted";
      if (sub && on) post("/push/subscribe", sub).catch(function () {}); // por si la cuenta ha cambiado
      paint();
    }).catch(paint);
    btn.addEventListener("click", function () {
      btn.disabled = true;
      say("");
      var done = function () { btn.disabled = false; paint(); };
      if (on) {
        navigator.serviceWorker.getRegistration("/").then(function (reg) {
          return reg && reg.pushManager.getSubscription();
        }).then(function (sub) {
          if (!sub) return;
          return post("/push/unsubscribe", sub).then(function () { return sub.unsubscribe(); });
        }).then(function () { on = false; done(); }).catch(function () { say("No se ha podido desactivar. Inténtalo de nuevo."); done(); });
        return;
      }
      Notification.requestPermission().then(function (perm) {
        if (perm !== "granted") {
          throw new Error(perm === "denied" ? "denied" : "dismissed");
        }
        return Promise.all([
          navigator.serviceWorker.register("/sw.js", { scope: "/" }).then(function () { return navigator.serviceWorker.ready; }),
          fetch("/push/key", { credentials: "same-origin" }).then(function (r) { return r.json(); })
        ]);
      }).then(function (res) {
        return res[0].pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: b64(res[1].key) });
      }).then(function (sub) {
        return post("/push/subscribe", sub);
      }).then(function () {
        on = true;
        say("Listo: te avisaremos cuando haya algo nuevo.");
        done();
      }).catch(function (err) {
        say(err && err.message === "denied"
          ? "Has bloqueado las notificaciones de esta web. Actívalas en los ajustes del navegador y vuelve a intentarlo."
          : err && err.message === "dismissed" ? "" : "No se han podido activar los avisos en este navegador.");
        done();
      });
    });
  })();

  // Favoritos sin recargar la página.
  document.querySelectorAll("form[data-fav]").forEach(function (form) {
    form.addEventListener("submit", function (e) {
      if (!window.fetch) return;
      e.preventDefault();
      var btn = form.querySelector("button");
      fetch(form.action, { method: "POST", body: new FormData(form), headers: { "X-Requested-With": "fetch" }, credentials: "same-origin" })
        .then(function (r) { if (!r.ok) throw new Error(); return r.json(); })
        .then(function (d) {
          btn.classList.toggle("on", d.fav);
          btn.setAttribute("aria-pressed", d.fav ? "true" : "false");
          btn.querySelector("span").textContent = d.fav ? "En favoritos" : "Favorito";
        })
        .catch(function () { form.submit(); });
    });
  });
})();
