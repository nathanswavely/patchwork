// Resolve the theme before first paint to avoid a flash of the wrong
// mode. The same rule as Liquid Textile's initTheme, which
// stores/theme.svelte.js runs once the bundle loads: a stored light or
// dark, else the system's. Anything else stored (an old 'system') is
// no choice.
//
// Served as a same-origin classic script rather than inline in index.html
// so the SPA's Content-Security-Policy can keep `script-src 'self'` with
// no `'unsafe-inline'`.
(function () {
  try {
    var pref = localStorage.getItem('patchwork-theme');
    var theme = pref === 'light' || pref === 'dark'
      ? pref
      : (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
    document.documentElement.setAttribute('data-theme', theme);
  } catch (e) {}
})();
