const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.29.2-579-51ed5512eaa232aa/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
