const { chromium } = require('playwright');
const fs = require('fs');
const [,, outDir, tag, variantCss] = process.argv;
fs.mkdirSync(outDir, { recursive: true });
const PATCHES = [['orange-street-players','Orange Street Players','long'],['flicker-still','Flicker & Still','short'],['wallflower-mural-project','Wallflower Mural Project','none']];
const sleep = (ms) => new Promise(r => setTimeout(r, ms));
async function drag(page, x, y, steps) {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y, id: 1 }] });
  for (const [dx, dy] of steps) { await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: x + dx, y: y + dy, id: 1 }] }); await sleep(30); }
  await sleep(120);
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  await cdp.detach();
}
async function metrics(page) {
  return page.evaluate(() => {
    const r = (el) => { if (!el) return null; const b = el.getBoundingClientRect(); return { top: Math.round(b.top), bottom: Math.round(b.bottom) }; };
    const s = document.querySelector('.dock.sheet');
    return { vh: innerHeight, sheet: r(s), expanded: s?.classList.contains('expanded'),
      name: r(s?.querySelector('.profile-name')), action: r(s?.querySelector('.profile-actions .lt-btn, .profile-actions .standing')),
      actionText: s?.querySelector('.profile-actions')?.innerText.trim().replace(/\s+/g,' '),
      scrollTop: s?.querySelector('.dock-scroll')?.scrollTop,
      scrim: (() => { const e = document.querySelector('.dock-scrim'); if (!e) return null; const c = getComputedStyle(e); return { opacity: c.opacity, pe: c.pointerEvents }; })() };
  });
}
async function openFromQuilt(page, name) {
  await page.goto('http://127.0.0.1:8080/');
  await page.waitForSelector('.patch-label', { timeout: 20000 });
  await sleep(1200);
  const label = page.locator('.patch-label', { hasText: name }).first();
  if (await label.count() === 0) throw new Error('no badge for ' + name);
  const lb = await label.boundingBox(); await page.touchscreen.tap(lb.x + lb.width/2, lb.y + lb.height/2);
  await page.waitForSelector('.dock.sheet');
  await sleep(900);
}
(async () => {
  const browser = await chromium.launch();
  const results = [];
  const fails = [];
  for (const [w, h] of [[390, 844], [360, 740]]) {
    const ctx = await browser.newContext({ viewport: { width: w, height: h }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
    const page = await ctx.newPage();
    await page.addInitScript(() => { try { localStorage.setItem('patchwork_intro_dismissed', '1'); } catch {} });
    if (variantCss) await page.addInitScript((css) => { addEventListener('DOMContentLoaded', () => { const s = document.createElement('style'); s.textContent = css; document.head.appendChild(s); }); }, variantCss);
    const restTops = [];
    for (const [slug, name, kind] of PATCHES) {
      const p = `${outDir}/${tag}-${w}-${kind}`;
      await openFromQuilt(page, name);
      const rest = await metrics(page); restTops.push(rest.sheet.top);
      await page.screenshot({ path: `${p}-1-rest.png` });
      const followIn = rest.action && rest.action.top >= 0 && rest.action.bottom <= rest.vh;
      const nameIn = rest.name && rest.name.top >= 0 && rest.name.bottom <= rest.vh;
      if (!followIn) fails.push(`${w} ${kind}: action not in viewport at rest ${JSON.stringify(rest.action)}`);
      if (!nameIn) fails.push(`${w} ${kind}: name not in viewport at rest ${JSON.stringify(rest.name)}`);
      if (rest.scrollTop) fails.push(`${w} ${kind}: opened scrolled ${rest.scrollTop}`);
      // drag up from just under the sheet's top
      const sy = Math.min(h - 40, Math.max(rest.sheet.top, 0) + 150);
      await drag(page, 120, sy, [[0,-10],[0,-60],[0,-140],[0,-240],[0,-320]]);
      await sleep(600);
      const ext = await metrics(page);
      await page.screenshot({ path: `${p}-2-extended.png` });
      if (!ext.expanded) fails.push(`${w} ${kind}: drag up did not extend`);
      // scroll inside
      await drag(page, 120, h - 150, [[0,-20],[0,-120],[0,-250],[0,-380]]);
      await sleep(700);
      const scr = await metrics(page);
      await page.screenshot({ path: `${p}-3-scrolled.png` });
      // back to top, then drag down
      await page.evaluate(() => { document.querySelector('.dock-scroll').scrollTop = 0; });
      await sleep(200);
      await drag(page, 120, 300, [[0,10],[0,80],[0,180],[0,260],[0,320]]);
      await sleep(600);
      const back = await metrics(page);
      await page.screenshot({ path: `${p}-4-back-at-rest.png` });
      if (back.expanded) fails.push(`${w} ${kind}: drag down did not return to rest`);
      if (back.sheet.top !== rest.sheet.top) fails.push(`${w} ${kind}: rest top after return ${back.sheet.top} != ${rest.sheet.top}`);
      // drag down again dismisses
      await drag(page, 120, Math.min(h - 30, Math.max(back.sheet.top,0) + 60), [[0,10],[0,60],[0,140],[0,200]]);
      await sleep(600);
      const gone = await page.locator('.dock.sheet').count();
      if (gone !== 0) fails.push(`${w} ${kind}: second drag down did not dismiss`);
      results.push({ w, kind, rest, ext, scrolledTo: scr.scrollTop, back: back.sheet, dismissed: gone === 0 });
    }
    if (new Set(restTops).size !== 1) fails.push(`${w}: resting tops differ ${restTops}`);
    // every reachable badge: same top, action on screen
    if (process.env.SWEEP) {
      await page.goto('http://127.0.0.1:8080/'); await page.waitForSelector('.patch-label'); await sleep(1500);
      const all = await page.$$eval('.patch-label', els => els.map(e => { const r = e.getBoundingClientRect(); const cx = r.x + r.width/2, cy = r.y + r.height/2; return [e.innerText.trim().split('\n')[0], cx, cy, e.contains(document.elementFromPoint(cx, cy))]; }).filter(x => x[3]));
      for (const [nm] of all) {
        await openFromQuilt(page, nm);
        const m = await metrics(page);
        const ok = m.action && m.action.top >= 0 && m.action.bottom <= m.vh && m.name.top >= 0;
        console.log('sweep', w, nm, 'top', m.sheet.top, 'name', JSON.stringify(m.name), 'action', JSON.stringify(m.action), m.actionText);
        if (!ok) fails.push(`${w} sweep ${nm}: action/name off screen`);
        if (m.sheet.top !== restTops[0]) fails.push(`${w} sweep ${nm}: top ${m.sheet.top}`);
      }
    }
    // map
    await page.goto('http://127.0.0.1:8080/map');
    await page.waitForSelector('.leaflet-marker-icon', { timeout: 20000 });
    await sleep(2500);
    await page.screenshot({ path: `${outDir}/${tag}-${w}-map-0.png` });
    const mb = await page.getByText('Mill 72', { exact: true }).first().boundingBox();
    await page.touchscreen.tap(mb.x - 22, mb.y + mb.height / 2);
    try {
      await page.waitForSelector('.dock.sheet', { timeout: 5000 }); await sleep(900);
      const rest = await metrics(page);
      await page.screenshot({ path: `${outDir}/${tag}-${w}-map-1-rest.png` });
      if (restTops[0] !== rest.sheet.top) fails.push(`${w} map: rest top ${rest.sheet.top} != quilt ${restTops[0]}`);
      await drag(page, 120, Math.min(h - 40, Math.max(rest.sheet.top,0) + 150), [[0,-10],[0,-60],[0,-140],[0,-240],[0,-320]]);
      await sleep(600);
      const ext = await metrics(page);
      await page.screenshot({ path: `${outDir}/${tag}-${w}-map-2-extended.png` });
      results.push({ w, kind: 'map', rest, ext });
    } catch (e) { fails.push(`${w} map: ${e.message.split('\n')[0]}`); }
    await ctx.close();
  }
  await browser.close();
  console.log(JSON.stringify(results, null, 1));
  console.log('FAILS', fails.length); fails.forEach(f => console.log(' -', f));
})();
