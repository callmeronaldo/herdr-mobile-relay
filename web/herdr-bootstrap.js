const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.29.2-584-394654739c2b9a4e/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
