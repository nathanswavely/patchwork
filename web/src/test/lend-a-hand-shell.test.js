/**
 * The "Lend a hand" page is a shell the help-request slices fill
 * (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md): a
 * registry each slice appends to, a page that renders it, and a workspace
 * tab that appears only once there is something behind it.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { helpSections } from '../lib/helpSections.js';
import { workspaceTabs } from '../lib/patchWorkspace.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const ids = (tabs) => tabs.map((t) => t.id);
const oneSection = [{ id: 'volunteers', label: 'Volunteers', component: null, forCoordinators: false }];

describe('the section registry', () => {
  it('is exported, an array, and empty until a slice adds to it', () => {
    expect(Array.isArray(helpSections)).toBe(true);
    expect(helpSections).toEqual([]);
  });

  it('says what an entry is', () => {
    const src = source('lib/helpSections.js');
    expect(src).toContain('{ id, label, component, forCoordinators }');
  });
});

describe('the workspace tab', () => {
  it('is absent while the registry is empty, for everyone', () => {
    for (const membershipRole of ['admin', 'member', 'follower', '']) {
      expect(ids(workspaceTabs({ isAdmin: membershipRole === 'admin', membershipRole }))).not.toContain('lend-a-hand');
    }
  });

  it('appears for the room once a section exists', () => {
    const admin = workspaceTabs({ isAdmin: true, membershipRole: 'admin', helpSections: oneSection });
    expect(ids(admin)).toEqual(['governance', 'members', 'events', 'noticeboard', 'lend-a-hand', 'settings']);
    expect(admin.find((t) => t.id === 'lend-a-hand').label).toBe('Lend a hand');
    expect(ids(workspaceTabs({ membershipRole: 'member', helpSections: oneSection }))).toContain('lend-a-hand');
  });

  it('never appears for a follower, an outsider, an instance admin with no role, or an unclaimed patch', () => {
    expect(ids(workspaceTabs({ membershipRole: 'follower', helpSections: oneSection }))).not.toContain('lend-a-hand');
    expect(ids(workspaceTabs({ membershipRole: '', helpSections: oneSection }))).not.toContain('lend-a-hand');
    expect(ids(workspaceTabs({ isAdmin: true, membershipRole: '', helpSections: oneSection }))).not.toContain('lend-a-hand');
    expect(ids(workspaceTabs({ isUnclaimed: true, isAdmin: true, membershipRole: 'admin', helpSections: oneSection }))).not.toContain('lend-a-hand');
  });

  it('has an icon in the patch shell', () => {
    expect(source('components/PatchShell.svelte')).toMatch(/'lend-a-hand': HandHeart/);
  });
});

describe('the route and the page', () => {
  const routes = source('lib/appRoutes.js');
  const app = source('App.svelte');
  const page = source('pages/PatchHelpDesk.svelte');

  it('is registered, a section path before the bare one', () => {
    const section = routes.indexOf("addRoute('/patches/:slug/lend-a-hand/:section', 'patchHelpDeskSection')");
    const bare = routes.indexOf("addRoute('/patches/:slug/lend-a-hand', 'patchHelpDesk')");
    expect(section).toBeGreaterThan(-1);
    expect(bare).toBeGreaterThan(section);
  });

  it('renders inside the patch shell, signed in, on its own tab', () => {
    expect(app).toContain("import PatchHelpDesk from './pages/PatchHelpDesk.svelte'");
    expect(app.match(/'patchHelpDesk', 'patchHelpDeskSection'/g)).toHaveLength(2); // shell routes and auth-guarded
    expect(app).toContain("if (name.startsWith('patchHelpDesk')) return 'lend-a-hand';");
    expect(app).toContain('<PatchHelpDesk />');
  });

  it('renders the registry and passes each section the slug and the patch', () => {
    expect(page).toContain("import { helpSections } from '../lib/helpSections.js'");
    expect(page).toContain('<Section {slug} {node} />');
    expect(page).toContain('<h1>Lend a hand</h1>');
  });

  it('shows nothing with no sections', () => {
    expect(page).toMatch(/\{#if sections\.length > 0\}/);
  });

  it('asks who coordinates only when a section is for coordinators', () => {
    expect(page).toMatch(/if \(!slug \|\| !inRoom \|\| !wantsCoordinators\) return;/);
  });
});
