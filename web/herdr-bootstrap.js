const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.29.2-579-783ed37a7f0d7001/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
