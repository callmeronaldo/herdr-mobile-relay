const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.29.2-586-be4a844f6c584cf1/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
