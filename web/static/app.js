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

  // Subida de vídeo con barra de progreso.
  var form = document.getElementById("upload-form");
  if (form) {
    var fileInput = form.querySelector("input[type=file]");
    var drop = form.querySelector(".drop");
    fileInput.addEventListener("change", function () {
      var f = fileInput.files && fileInput.files[0];
      if (!f) return;
      drop.classList.add("has-file");
      drop.querySelector(".drop-title").textContent = f.name;
      drop.querySelector(".drop-name").textContent = (f.size / 1073741824 >= 1 ? (f.size / 1073741824).toFixed(1) + " GB" : Math.round(f.size / 1048576) + " MB") + " · toca para cambiarlo";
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
      var file = form.querySelector("input[type=file]");
      if (!file.files.length) { file.focus(); return; }

      var xhr = new XMLHttpRequest();
      xhr.open("POST", form.action);
      xhr.setRequestHeader("X-Requested-With", "fetch");
      xhr.setRequestHeader("X-CSRF-Token", form.getAttribute("data-csrf"));
      xhr.responseType = "json";

      xhr.upload.addEventListener("progress", function (ev) {
        if (!ev.lengthComputable) return;
        var pct = Math.floor((ev.loaded / ev.total) * 100);
        bar.value = pct;
        label.textContent = pct < 100 ? pct + " %" : "Guardando…";
      });
      xhr.addEventListener("load", function () {
        uploading = false;
        var res = xhr.response || {};
        if (xhr.status >= 200 && xhr.status < 300 && res.redirect) {
          // Marca de tiempo para forzar la recarga aunque la URL sea la misma.
          var parts = res.redirect.split("#");
          window.location.href = parts[0] + "&t=" + Date.now() + (parts[1] ? "#" + parts[1] : "");
          return;
        }
        fail(res.error || "No se pudo subir el vídeo (código " + xhr.status + ").");
      });
      xhr.addEventListener("error", function () { uploading = false; fail("Se ha perdido la conexión durante la subida."); });

      function fail(msg) {
        errBox.textContent = msg;
        errBox.hidden = false;
        box.hidden = true;
        submit.disabled = false;
        submit.textContent = "Subir";
      }

      errBox.hidden = true;
      box.hidden = false;
      bar.value = 0;
      label.textContent = "0 %";
      submit.disabled = true;
      submit.textContent = "Subiendo… no cierres esta página";
      uploading = true;
      xhr.send(new FormData(form));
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
