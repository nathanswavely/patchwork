/**
 * The About page and the lining page (CONTEXT.md "About page", "Lining",
 * docs/adr/040) are public surfaces reached from the global bar and the
 * intro card. There is no Svelte render library here, so — matching
 * scope-routing.test.js's approach — the routing wiring is asserted
 * against source text: the route must be registered, and it must render
 * inside SocialShell like the Label does, not fall through to the
 * "Page not found" branch or get swallowed by an auth gate.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('About and Lining routes', () => {
  const app = source('App.svelte');

  it('registers /about and /lining', () => {
    expect(source('lib/appRoutes.js')).toContain("addRoute('/about', 'about')");
    expect(source('lib/appRoutes.js')).toContain("addRoute('/lining', 'lining')");
  });

  it('renders both inside the social shell, not the standalone/admin/workspace shells', () => {
    expect(app).toMatch(/routeName === 'about'[\s\S]{0,20}<About \/>/);
    expect(app).toMatch(/routeName === 'lining'[\s\S]{0,20}<Lining \/>/);
    // Neither route requires auth — both are public, readable logged out,
    // like /label and the legal documents.
    const authRequiredMatch = app.match(/let authRequired = \$derived\(\s*\[([\s\S]*?)\]\.includes\(routeName\)\s*\)/);
    expect(authRequiredMatch).not.toBeNull();
    expect(authRequiredMatch[1]).not.toContain("'about'");
    expect(authRequiredMatch[1]).not.toContain("'lining'");
  });

  it('imports the About and Lining page components', () => {
    expect(app).toContain("import About from './pages/About.svelte'");
    expect(app).toContain("import Lining from './pages/Lining.svelte'");
  });
});

describe('The sidebar exposes "What is Patchwork?" to anonymous visitors', () => {
  const shell = shellSource();
  const bar = source('components/GlobalBar.svelte');

  it('links to /about from the sidebar rail', () => {
    expect(shell).toContain('href="/about"');
    expect(shell).toContain('What is Patchwork?');
  });

  // This used to require the bar to carry no /about link at all. That rule
  // was about the anonymous bar, which has no room (docs/adr/040), and it
  // still holds there. Signed in is different: a newcomer looked in the user
  // menu for "what is this", and "The Label" did not read as the answer
  // (GitHub issue 576), so About is a row of that menu, above the Label.
  it('keeps the anonymous bar free of /about and puts About in the user menu, above the Label', () => {
    const anonymous = bar.indexOf('<!-- Anonymous: auth entries only');
    expect(anonymous).toBeGreaterThan(-1);
    const signedOut = bar.slice(anonymous);
    expect(signedOut).toContain('class="bar-display-btn"');
    expect(signedOut).not.toContain('href="/about"');

    const menu = bar.slice(bar.indexOf('class="lt-popover user-dropdown"'), anonymous);
    const about = menu.indexOf('href="/about"');
    const label = menu.indexOf('href="/label"');
    expect(about).toBeGreaterThan(-1);
    expect(label).toBeGreaterThan(about);
    expect(menu).toMatch(/href="\/about".*>About<\/a>/);
  });
});

// The mobile quilt's info button opens the Label's summary sheet. It ends
// with two links, About first and then the Label, and the About link uses
// the user menu's word so the two agree. The sentence that used to sit
// above the single link ("Run by real people and open source...") is gone.
describe('The Label sheet on the mobile quilt links to /about before the Label', () => {
  const shell = shellSource();
  const sheets = source('components/ShellSheets.svelte');
  const sheet = sheets.slice(sheets.indexOf('<div class="label-sheet">'), sheets.indexOf('<style>'));

  it('ends with About, then Read the Label, each closing the sheet', () => {
    const about = sheet.indexOf('href="/about"');
    const label = sheet.indexOf('href="/label"');
    expect(about).toBeGreaterThan(-1);
    expect(label).toBeGreaterThan(about);
    expect(sheet).toMatch(/labelSheetOpen = false; navigate\('\/about'\)[\s\S]*?>\s*About\s*<\/a>/);
    expect(sheet).toMatch(/labelSheetOpen = false; navigate\('\/label'\)[\s\S]*?>\s*Read the Label &rarr;\s*<\/a>/);
  });

  it('keeps the name and the stewards, and drops the old closing sentence', () => {
    expect(sheet).toContain('<strong>{getInstanceName()}</strong>');
    expect(sheet).toContain('Stewarded by');
    expect(shell).not.toContain('Run by real people and open source');
  });

  // docs/adr/2026-12-17-the-running-cost-is-on-the-label-page-alone.md:
  // a figure per month under the quilt's name read as a subscription price.
  it('shows the running cost on the Label page and in no summary of it', () => {
    const read = (p) => readFileSync(resolve(process.cwd(), 'src', p), 'utf8');
    for (const p of ['components/ShellSheets.svelte', 'components/LabelGist.svelte', 'pages/Welcome.svelte']) {
      expect(read(p)).not.toContain('total_monthly_minor');
    }
    expect(read('pages/Label.svelte')).toContain('total_monthly_minor');
  });

  it('still renders only for a published Label, and gives each link a thumb’s height', () => {
    expect(shell).toContain('{#if labelSheetOpen && label?.published && !dockOpen}');
    expect(shell).toMatch(/\.label-sheet-link \{[^}]*min-height: var\(--lt-target\);/);
  });
});

describe('The footer keeps a standing path to /about after sign-in', () => {
  const footer = source('components/LabelFooter.svelte');

  it('links to /about from both densities, ungated', () => {
    // The sidebar entry above is anonymous-only, so this is the only
    // standing path once you sign in — it must not sit inside the
    // `label?.published` branches the Label links live in.
    const aboutLinks = footer.match(/href="\/about"[\s\S]*?>About Patchwork</g) || [];
    expect(aboutLinks).toHaveLength(2); // overlay strip + page footer
    // Gated the way the legal links are — which is to say, not at all.
    const gatedBlocks = footer.match(/\{#if label\?\.published\}[\s\S]*?\{\/if\}/g) || [];
    for (const block of gatedBlocks) expect(block).not.toContain('/about');
  });
});

describe('SocialShell mounts the intro card', () => {
  const shell = shellSource();

  it('imports and renders IntroCard', () => {
    expect(shell).toContain("import IntroCard from './IntroCard.svelte'");
    expect(shell).toMatch(/<IntroCard\s+\{routeName\}\s*\/>/);
  });
});

// The shell's markup and rules now live in SocialShell and the children it
// was split into; assertions about "the shell" read all of them.
function shellSource() {
  return [
    'components/SocialShell.svelte',
    'components/QuiltScopeSwitcher.svelte',
    'components/CanvasControls.svelte',
    'components/ShellRail.svelte',
    'components/ShellSheets.svelte',
  ].map((p) => source(p)).join('\n');
}
