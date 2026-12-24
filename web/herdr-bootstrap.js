const e = new URL(window.__HERDR_ENTRY__ || "/builds/0.30.1-583-498abf60eb220b5e/index.html", location);
  e.search = location.search;
  e.hash = location.hash;
  location.replace(e);
