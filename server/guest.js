(() => {
  const chrome = __DUMPS_CHROME__;
  const memory = () => {
    const data = new Map();
    const api = {
      getItem: (k) => (data.has(String(k)) ? data.get(String(k)) : null),
      setItem: (k, v) => { data.set(String(k), String(v)); },
      removeItem: (k) => { data.delete(String(k)); },
      clear: () => data.clear(),
      key: (i) => [...data.keys()][i] ?? null,
    };
    return new Proxy(api, {
      get: (t, k) => (k === "length" ? data.size : k in t ? t[k] : data.get(k)),
      set: (t, k, v) => { data.set(String(k), String(v)); return true; },
      has: (t, k) => k in t || data.has(k),
      deleteProperty: (t, k) => { data.delete(k); return true; },
      ownKeys: () => [...data.keys()],
      getOwnPropertyDescriptor: (t, k) => (data.has(k) ? { value: data.get(k), writable: true, enumerable: true, configurable: true } : undefined),
    });
  };
  for (const name of ["localStorage", "sessionStorage"]) {
    const value = memory();
    Object.defineProperty(window, name, { configurable: true, get: () => value });
  }
  const jar = new Map();
  Object.defineProperty(document, "cookie", {
    configurable: true,
    get: () => [...jar].map(([k, v]) => `${k}=${v}`).join("; "),
    set: (raw) => {
      const [pair, ...attrs] = String(raw).split(";");
      const at = pair.indexOf("=");
      const name = pair.slice(0, Math.max(at, 0)).trim();
      if (attrs.some((a) => /^\s*max-age\s*=\s*(0|-)/i.test(a) || (/^\s*expires\s*=/i.test(a) && Date.parse(a.split("=")[1]) < Date.now()))) jar.delete(name);
      else jar.set(name, pair.slice(at + 1).trim());
    },
  });
  document.addEventListener("DOMContentLoaded", () => {
    const bar = document.createElement("dumps-bar");
    bar.setAttribute("dump-title", chrome.title);
    bar.setAttribute("dump-url", chrome.url);
    const footer = document.createElement("dumps-footer");
    footer.setAttribute("dump-url", chrome.url);
    footer.setAttribute("authors", chrome.authors);
    for (const el of [bar, footer]) el.style.setProperty("display", "block", "important");
    document.querySelectorAll("dumps-bar, dumps-footer").forEach((el) => el.remove());
    document.body.prepend(bar);
    document.body.append(footer);
  });
})();
