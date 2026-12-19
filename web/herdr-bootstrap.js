const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.29.2-580-cae6462f1fbd2bb2/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
