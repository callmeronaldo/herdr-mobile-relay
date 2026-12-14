const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.29.2-580-b5c63f72735394fc/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
