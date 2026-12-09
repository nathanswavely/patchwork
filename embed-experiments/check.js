const { chromium } = require('playwright');
const assert = require('assert');
const QUILT = 'http://127.0.0.1:8080';
const out = process.argv[2];
(async () => {
  const browser = await chromium.launch();
  const results = [];
  const ok = (name, cond, detail = '') => { results.push(`${cond ? 'PASS' : 'FAIL'}  ${name}${detail ? ' — ' + detail : ''}`); if (!cond) process.exitCode = 1; };

  for (const scheme of ['light', 'dark']) {
    const ctx = await browser.newContext({ viewport: { width: 1000, height: 3700 }, deviceScaleFactor: 1, colorScheme: scheme });
    const page = await ctx.newPage();
    const origins = new Set(); const setCookies = []; const embedResponses = []; const csp = [];
    page.on('request', (r) => origins.add(new URL(r.url()).origin));
    page.on('response', async (r) => {
      if (r.url().includes('/embed/')) {
        const h = await r.allHeaders();
        embedResponses.push({ url: r.url(), status: r.status(), h });
        if (h['set-cookie']) setCookies.push(r.url());
      }
    });
    page.on('console', (m) => { if (/Content Security Policy|Refused/i.test(m.text())) csp.push(m.text()); });
    await page.goto('http://127.0.0.1:9090/index.html', { waitUntil: 'networkidle' });
    await page.screenshot({ path: `${out}/host-visitor-${scheme}.png`, fullPage: true });

    const pages = embedResponses.filter((e) => new URL(e.url).pathname.startsWith('/embed/patches/'));
    const fonts = embedResponses.filter((e) => new URL(e.url).pathname === '/embed/font.woff2');
    ok(`[${scheme}] eight framed pages, and the only other quilt request is its typeface`, pages.length === 8 && pages.length + fonts.length === embedResponses.length && fonts.every((f) => f.status === 200), `${pages.length} pages, ${fonts.length} font`);
    ok(`[${scheme}] no Set-Cookie on any embed response`, setCookies.length === 0);
    ok(`[${scheme}] no cookies in the browser after load`, (await ctx.cookies()).length === 0);
    const allowed = new Set([QUILT, 'http://127.0.0.1:9090']);
    const other = [...origins].filter((o) => !allowed.has(o));
    ok(`[${scheme}] no request to any origin but the host page's and the quilt's`, other.length === 0, [...origins].join(', '));
    const quiltReqs = embedResponses.map((e) => new URL(e.url).pathname);
    ok(`[${scheme}] every quilt request is under /embed/`, quiltReqs.every((p) => p.startsWith('/embed/')));
    ok(`[${scheme}] no CSP violation, so the style hash matches`, csp.length === 0, csp.join(' | '));

    // Storage and scripts inside each frame. The frames are sandboxed, so
    // their own storage is unreachable; asked from the frame it must throw
    // or be empty, and the document must hold no script element.
    let frames = 0;
    for (const f of page.frames()) {
      if (!f.url().includes('/embed/')) continue;
      frames++;
      const state = await f.evaluate(() => {
        const read = (fn) => { try { return fn(); } catch (e) { return 'blocked'; } };
        return {
          scripts: document.scripts.length,
          cookie: read(() => document.cookie),
          local: read(() => localStorage.length),
          session: read(() => sessionStorage.length),
          links: [...document.links].map((a) => [a.target, a.rel, a.origin]),
          bg: getComputedStyle(document.body).backgroundColor, font: document.fonts.check('15px "Space Grotesk Variable"'),
          scroll: document.documentElement.scrollHeight, client: document.documentElement.clientHeight,
          overflowX: document.documentElement.scrollWidth > document.documentElement.clientWidth,
        };
      }).catch((e) => ({ error: String(e) }));
      ok(`[${scheme}] frame ${f.url().split('/embed/patches/')[1]}: no script, cookie or storage`,
        state.scripts === 0 && state.font &&  (state.cookie === '' || state.cookie === 'blocked') && (state.local === 0 || state.local === 'blocked') && (state.session === 0 || state.session === 'blocked'),
        JSON.stringify({ scripts: state.scripts, cookie: state.cookie, local: state.local, session: state.session, bg: state.bg, scroll: state.scroll, client: state.client, overflowX: state.overflowX, err: state.error }));
      ok(`[${scheme}] frame links all open a new tab`, (state.links || []).every((l) => l[0] === '_blank' && /noopener/.test(l[1])));
    }
    ok(`[${scheme}] eight frames inspected`, frames === 8, String(frames));
    await ctx.close();
  }

  // A private patch and a slug nobody has answer identically.
  const ctx = await browser.newContext();
  const get = async (slug) => { const r = await ctx.request.get(`${QUILT}/embed/patches/${slug}/events?theme=dark`); const h = r.headers(); delete h.date; return { status: r.status(), body: await r.text(), h: JSON.stringify(h, Object.keys(h).sort()) }; };
  const priv = await get('flicker-still'), none = await get('granary-hall-nope'), unclaimed = await get('granary-hall');
  ok('private patch and nonexistent slug: same status', priv.status === 404 && none.status === 404, `${priv.status}/${none.status}`);
  ok('private patch and nonexistent slug: same body', priv.body === none.body);
  ok('private patch and nonexistent slug: same headers', priv.h === none.h, none.h);
  ok('unclaimed patch answers the same as both', unclaimed.status === 404 && unclaimed.body === none.body && unclaimed.h === none.h);

  // The app itself refuses to be framed; the embed does not.
  const app = await ctx.request.get(`${QUILT}/patches/the-selvage`);
  ok('the app forbids framing', app.headers()['x-frame-options'] === 'DENY' && /frame-ancestors 'none'/.test(app.headers()['content-security-policy'] || ''));
  const withCookie = await ctx.request.get(`${QUILT}/embed/patches/the-selvage/events`, { headers: { Cookie: 'patchwork_session=dev-admin-token' } });
  const without = await ctx.request.get(`${QUILT}/embed/patches/the-selvage/events`);
  ok('a session cookie changes nothing in the embed', (await withCookie.text()) === (await without.text()) && !withCookie.headers()['set-cookie']);

  console.log(results.join('\n'));
  await browser.close();
})();
