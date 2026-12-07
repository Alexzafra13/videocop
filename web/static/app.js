(function () {
  "use strict";

  // Ordenar la galería al cambiar el selector.
  document.querySelectorAll("select[data-autosubmit]").forEach(function (el) {
    el.addEventListener("change", function () { el.form.submit(); });
  });

  // Confirmación antes de acciones destructivas.
  document.querySelectorAll("form[data-confirm]").forEach(function (form) {
    form.addEventListener("submit", function (e) {
      if (!window.confirm(form.getAttribute("data-confirm"))) e.preventDefault();
    });
  });

  // Botón «Volver».
  document.querySelectorAll("[data-back]").forEach(function (el) {
    el.addEventListener("click", function (e) {
      if (window.history.length > 1) { e.preventDefault(); window.history.back(); }
    });
  });

  // Copiar credenciales.
  document.querySelectorAll("[data-copy]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var target = document.querySelector(btn.getAttribute("data-copy"));
      if (!target) return;
      var text = target.textContent;
      var done = function () {
        var old = btn.textContent;
        btn.textContent = "Copiado";
        setTimeout(function () { btn.textContent = old; }, 1600);
      };
      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(text).then(done);
      } else {
        var range = document.createRange();
        range.selectNodeContents(target);
        var sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
        try { document.execCommand("copy"); done(); } catch (e) { /* el usuario puede copiar a mano */ }
      }
    });
  });

  // Menús desplegables: solo uno abierto, se cierran al pulsar fuera o con Escape.
  var menus = document.querySelectorAll("details.menu, details.disclosure");
  menus.forEach(function (d) {
    d.addEventListener("toggle", function () {
      if (!d.open) return;
      menus.forEach(function (o) { if (o !== d && o.classList.contains("menu")) o.open = false; });
      var first = d.querySelector("input:not([type=hidden]), select, textarea");
      if (first && d.classList.contains("disclosure")) first.focus();
    });
  });
  document.addEventListener("click", function (e) {
    document.querySelectorAll("details.menu[open]").forEach(function (d) {
      if (!d.contains(e.target)) d.open = false;
    });
  });
  document.addEventListener("keydown", function (e) {
    if (e.key !== "Escape") return;
    document.querySelectorAll("details.menu[open]").forEach(function (d) {
      d.open = false;
      d.querySelector("summary").focus();
    });
  });

  // Subida de vídeo con barra de progreso.
  var form = document.getElementById("upload-form");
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
      submit.textContent = "Subiendo…";
      uploading = true;
      xhr.send(new FormData(form));
    });
  }

  // Progreso de conversión en el panel.
  var pending = document.querySelectorAll('tr[data-status="queued"], tr[data-status="processing"]');
  if (pending.length) {
    var poll = function () {
      fetch("/admin/api/videos", { credentials: "same-origin", cache: "no-store" })
        .then(function (r) { return r.ok ? r.json() : Promise.reject(); })
        .then(function (list) {
          var reload = false;
          list.forEach(function (v) {
            var row = document.querySelector('tr[data-video="' + v.id + '"]');
            if (!row) return;
            var before = row.getAttribute("data-status");
            if (before !== v.status) { reload = true; return; }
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
})();
