// TEMPORARY. Remove this whole directory before merge.
//
// The quilt's name in the bar on a narrow phone (GitHub issue 571): options
// for the owner to choose between, none of them shipped. Each option is a
// stylesheet injected into the running app by Playwright, so the app's own
// source carries no switch to take back out.
//
//   node nav-experiments/shoot.js          (app on http://127.0.0.1:8080, seeded with -dev-sessions)
//
// Writes one PNG per option (the bar at 390px and 360px, signed out and
// signed in, with both names) and measurements.json.
const { chromium } = require('playwright');
const fs = require('fs');
const path = require('path');
const BASE = 'http://127.0.0.1:8080';

const OPTIONS = {
  '0-as-shipped-on-this-branch': '',
  'A-smaller-type': `
    @media (max-width: 480px) {
      html .logo-label { font-size: 0.875rem !important; letter-spacing: -0.01em; }
      html .scope-btn { padding: 10px 6px !important; gap: 6px !important; }
    }`,
  'B-two-lines': `
    @media (max-width: 480px) {
      html .scope-btn { white-space: normal !important; text-align: left; }
      html .logo-label {
        white-space: normal !important; font-size: 0.95rem !important; line-height: 1.12 !important;
        display: -webkit-box !important; -webkit-line-clamp: 2; -webkit-box-orient: vertical;
        text-wrap: balance; overflow: hidden;
      }
    }`,
  'C-no-icon': `
    @media (max-width: 480px) {
      html .scope-btn .logo-icon { display: none !important; }
    }`,
  'D-display-button-moves-out-of-the-bar': `
    @media (max-width: 480px) {
      html .display-menu-container { display: none !important; }
    }`,
  'E-no-icon-and-smaller-type': `
    @media (max-width: 480px) {
      html .scope-btn .logo-icon { display: none !important; }
      html .logo-label { font-size: 0.875rem !important; letter-spacing: -0.01em; }
      html .scope-btn { padding: 10px 6px !important; gap: 6px !important; }
    }`,
};

const NAMES = ['Lancaster Patchwork', 'Lancaster Arts Patchwork'];
const WIDTHS = [390, 360];
const WHO = [['signed out', null], ['signed in', 'dev-active-token']];

(async () => {
  const browser = await chromium.launch();
  const results = [];
  for (const [option, css] of Object.entries(OPTIONS)) {
    const strips = [];
    for (const name of NAMES) for (const w of WIDTHS) for (const [who, token] of WHO) {
      const ctx = await browser.newContext({ viewport: { width: w, height: 700 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true });
      if (token) await ctx.addCookies([{ name: 'patchwork_session', value: token, url: BASE }]);
      await ctx.route('**/api/v1/instance', async (route) => {
        const r = await route.fetch(); const j = await r.json(); j.name = name;
        await route.fulfill({ response: r, json: j });
      });
      const page = await ctx.newPage();
      await page.goto(BASE + '/', { waitUntil: 'networkidle' });
      if (css) await page.addStyleTag({ content: css });
      await page.waitForTimeout(700);
      const m = await page.evaluate(() => {
        const el = document.querySelector('.logo-label');
        return {
          room: el.clientWidth, needs: el.scrollWidth,
          cut_px: Math.max(0, el.scrollWidth - el.clientWidth),
          lines: Math.round(el.clientHeight / parseFloat(getComputedStyle(el).lineHeight)),
          cut_vertically: el.scrollHeight - el.clientHeight > 4,
          font_px: parseFloat(getComputedStyle(el).fontSize),
        };
      });
      results.push({ option, name, width: w, who, ...m, whole: m.cut_px <= 1 && !m.cut_vertically });
      strips.push({ label: `${w}px, ${who}`, w, png: (await page.screenshot({ clip: { x: 0, y: 0, width: w, height: 60 } })).toString('base64') });
      await ctx.close();
    }
    // One sheet per option, laid out by the browser so no image library is needed.
    const sheet = await browser.newPage({ viewport: { width: 900, height: 400 }, deviceScaleFactor: 2 });
    await sheet.setContent(`<body style="margin:16px;font:13px system-ui;background:#fff;color:#222">
      <h3 style="margin:0 0 12px">${option}</h3>
      <div style="display:grid;grid-template-columns:auto auto;gap:14px 20px;justify-content:start">
      ${strips.map((s) => `<div><div style="margin-bottom:3px;color:#555">${s.label}</div><img src="data:image/png;base64,${s.png}" style="width:${s.w}px;display:block;outline:1px solid #bbb"></div>`).join('')}
      </div></body>`);
    await sheet.locator('body').screenshot({ path: path.join(__dirname, `${option}.png`) });
    await sheet.close();
  }
  fs.writeFileSync(path.join(__dirname, 'measurements.json'), JSON.stringify(results, null, 1));
  for (const r of results) console.log(r.option.padEnd(40), r.name.padEnd(25), r.width, r.who.padEnd(10), r.whole ? 'whole' : `cut ${r.cut_px}px${r.cut_vertically ? ' (third line)' : ''}`, `${r.lines} line(s)`, `${r.font_px}px`);
  await browser.close();
})();
