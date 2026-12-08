// Service worker: solo para las notificaciones de contenido nuevo.
// No guarda nada en caché ni intercepta peticiones.
self.addEventListener("install", function () { self.skipWaiting(); });
self.addEventListener("activate", function (e) { e.waitUntil(self.clients.claim()); });

self.addEventListener("push", function (e) {
  var d = {};
  try { d = e.data ? e.data.json() : {}; } catch (err) { d = { body: e.data ? e.data.text() : "" }; }
  e.waitUntil(self.registration.showNotification(d.title || "Novedades", {
    body: d.body || "Hay contenido nuevo",
    icon: "/icon-192.png",
    badge: "/icon-192.png",
    tag: d.tag || "novedades",
    data: { url: d.url || "/" }
  }));
});

self.addEventListener("notificationclick", function (e) {
  e.notification.close();
  var url = new URL((e.notification.data && e.notification.data.url) || "/", self.location.origin).href;
  e.waitUntil(self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(function (list) {
    for (var i = 0; i < list.length; i++) {
      if (list[i].url.indexOf(self.location.origin) === 0 && "navigate" in list[i]) {
        return list[i].focus().then(function (c) { return c.navigate(url); });
      }
    }
    return self.clients.openWindow(url);
  }));
});
