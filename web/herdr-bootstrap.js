const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.29.2-578-78e3494df60d8835/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
