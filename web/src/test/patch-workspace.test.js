/**
 * Issue #6 — unclaimed patches must have a usable admin workspace.
 *
 * Before the fix, PatchShell returned an empty tab list for unclaimed patches
 * (zero navigation), and Patch Settings hardcoded Members/Notifications, which
 * are meaningless for a patch with no membership. The tab/section subset now
 * lives in pure helpers so it can be asserted directly.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { workspaceTabs, patchSettingsSections } from '../lib/patchWorkspace.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const ids = (tabs) => tabs.map((t) => t.id);

describe('#6: workspace tabs for unclaimed patches', () => {
  it('an instance admin gets Events and Settings — never zero tabs', () => {
    const tabs = workspaceTabs({ isUnclaimed: true, isAdmin: true });
    expect(ids(tabs)).toEqual(['events', 'settings']);
  });

  it('a non-admin viewer gets the Events tab but not Settings', () => {
    const tabs = workspaceTabs({ isUnclaimed: true, isAdmin: false, membershipRole: 'follower' });
    expect(ids(tabs)).toEqual(['events']);
  });

  it('never exposes Governance or Members on an unclaimed patch', () => {
    const tabs = workspaceTabs({ isUnclaimed: true, isAdmin: true });
    expect(ids(tabs)).not.toContain('governance');
    expect(ids(tabs)).not.toContain('members');
  });
});

describe('#6: workspace tabs for claimed patches are unchanged', () => {
  it('an admin gets the full row', () => {
    const tabs = workspaceTabs({ isUnclaimed: false, isAdmin: true, membershipRole: 'admin' });
    expect(ids(tabs)).toEqual(['governance', 'members', 'events', 'noticeboard', 'settings']);
  });

  it('a follower gets governance plus its permitted tabs, no settings', () => {
    const tabs = workspaceTabs({
      isUnclaimed: false,
      isAdmin: false,
      membershipRole: 'follower',
      followerPermissions: { members: false, events: true },
    });
    expect(ids(tabs)).toEqual(['governance', 'events']);
  });

  // docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md:
  // follower_permissions.events is now an enforced read ceiling in Go, not a
  // tab-hiding switch, so it never removes the Events tab any more — a
  // follower always gets it, and the list it shows is whatever the server
  // already answers for them (that patch's public events, when the switch
  // is off).
  it('a follower keeps the Events tab even with follower_permissions.events off', () => {
    const tabs = workspaceTabs({
      isUnclaimed: false,
      isAdmin: false,
      membershipRole: 'follower',
      followerPermissions: { events: false },
    });
    expect(ids(tabs)).toContain('events');
  });

  it('a plain member gets governance, members, events', () => {
    const tabs = workspaceTabs({ isUnclaimed: false, isAdmin: false, membershipRole: 'member' });
    expect(ids(tabs)).toEqual(['governance', 'members', 'events', 'noticeboard']);
  });

  // The noticeboard is the room's (docs/adr/081): an instance admin with no
  // role here has isAdmin set by the node payload and still gets no tab.
  it('an instance admin with no role gets settings but not the noticeboard', () => {
    const tabs = workspaceTabs({ isUnclaimed: false, isAdmin: true, membershipRole: '' });
    expect(ids(tabs)).toEqual(['governance', 'members', 'events', 'settings']);
  });
});

// "Lend a hand" (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md):
// the room's tab, and only while the patch takes volunteers.
describe('the Lend a hand tab', () => {
  it('is absent while the patch takes no volunteers, for everyone', () => {
    for (const membershipRole of ['admin', 'member', 'follower', '']) {
      expect(ids(workspaceTabs({ isAdmin: membershipRole === 'admin', membershipRole }))).not.toContain('lend-a-hand');
    }
  });

  it('appears for a member and an admin once it does, after the noticeboard', () => {
    expect(ids(workspaceTabs({ membershipRole: 'member', takesVolunteers: true })))
      .toEqual(['governance', 'members', 'events', 'noticeboard', 'lend-a-hand']);
    const admin = workspaceTabs({ isAdmin: true, membershipRole: 'admin', takesVolunteers: true });
    expect(ids(admin)).toEqual(['governance', 'members', 'events', 'noticeboard', 'lend-a-hand', 'settings']);
    expect(admin.find((t) => t.id === 'lend-a-hand').label).toBe('Lend a hand');
  });

  it('never appears for a follower, an outsider, an instance admin with no role, or an unclaimed patch', () => {
    expect(ids(workspaceTabs({ membershipRole: 'follower', takesVolunteers: true }))).not.toContain('lend-a-hand');
    expect(ids(workspaceTabs({ membershipRole: '', takesVolunteers: true }))).not.toContain('lend-a-hand');
    expect(ids(workspaceTabs({ isAdmin: true, membershipRole: '', takesVolunteers: true }))).not.toContain('lend-a-hand');
    expect(ids(workspaceTabs({ isUnclaimed: true, isAdmin: true, membershipRole: 'admin', takesVolunteers: true }))).not.toContain('lend-a-hand');
  });

  it('reads takes_volunteers off the node payload and has an icon', () => {
    const shell = source('components/PatchShell.svelte');
    expect(shell).toContain('takesVolunteers = data.takes_volunteers === true;');
    expect(shell).toMatch(/workspaceTabs\(\{[\s\S]*?takesVolunteers,[\s\S]*?\}\)/);
    expect(shell).toMatch(/'lend-a-hand': HandHeart/);
  });
});

describe('#6: settings sections filter on claim state', () => {
  it('unclaimed patches show Info, Appearance, Sources, Verification, Intro, Danger', () => {
    const secs = patchSettingsSections({ isUnclaimed: true });
    // Event sources appear here too: the instance admin holds unclaimed
    // calendars in trust and may attach feeds (docs/adr/031). Intro is
    // the one email to the owner who has not arrived yet
    // (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md).
    expect(secs.map((s) => s.id)).toEqual(['info', 'appearance', 'sources', 'verification', 'intro', 'danger']);
  });

  it('unclaimed patches drop Members and Notifications', () => {
    const secs = patchSettingsSections({ isUnclaimed: true }).map((s) => s.id);
    expect(secs).not.toContain('members');
    expect(secs).not.toContain('notifications');
  });

  it('claimed patches keep the full section list without Verification', () => {
    const secs = patchSettingsSections({ isUnclaimed: false }).map((s) => s.id);
    expect(secs).toEqual(['info', 'appearance', 'members', 'sources', 'noticeboard', 'help', 'notifications', 'danger']);
    expect(secs).not.toContain('verification');
  });
});

describe('#6: shells are wired to the helpers', () => {
  it('PatchShell derives tabs from workspaceTabs, not an empty unclaimed list', () => {
    const src = source('components/PatchShell.svelte');
    expect(src).toContain('workspaceTabs(');
    // The old empty-tab shortcut must be gone.
    expect(src).not.toContain('if (isUnclaimed) return [];');
  });

  it('PatchSettings derives sections from patchSettingsSections', () => {
    const src = source('pages/PatchSettings.svelte');
    expect(src).toContain('patchSettingsSections(');
  });

  it('the unclaimed profile Manage entry lands on events, not governance', () => {
    const src = source('components/PatchProfileGlimpses.svelte');
    expect(src).toMatch(/isUnclaimed[\s\S]*?\/patches\/\{slug\}\/events/);
  });
});

describe('Patch Settings drills down on a narrow screen', () => {
  const page = source('pages/PatchSettings.svelte');

  it('opts into the drill-down with its bare path as the list', () => {
    expect(page).toContain('<SettingsShell title="Patch Settings" {sections} {indexHref}>');
    expect(page).toContain('indexHref = $derived(sourcesOnly ? null : `/patches/${slug}/settings`)');
  });

  it('leaves the bare path alone on a narrow screen and redirects it on a wide one', () => {
    expect(page).toContain('if (indexHref && isNarrow()) return;');
  });
});

describe('the workspace tabs are a bottom bar on a narrow screen', () => {
  const shell = source('components/PatchShell.svelte');

  it('never has more than five tabs to fit unless the patch takes volunteers', () => {
    const most = workspaceTabs({ isAdmin: true, membershipRole: 'admin' });
    expect(ids(most)).toEqual(['governance', 'members', 'events', 'noticeboard', 'settings']);
    // An admin of a patch that takes volunteers has six and the bar holds
    // five, so on a phone Settings is a row in the patch name's sheet (barTabs below).
    expect(workspaceTabs({ isAdmin: true, membershipRole: 'admin', takesVolunteers: true })).toHaveLength(6);
    expect(shell).toContain("const IN_SHEET = new Set(['governance', 'settings']);");
    expect(shell).toContain('const barTabs = $derived(tabs.filter((t) => !IN_SHEET.has(t.id)));');
    expect(shell).toContain("class:in-sheet={IN_SHEET.has(tab.id)}");
    expect(shell).toMatch(/\.workspace-tab\.in-sheet \{\s*display: none;/);
    expect(shell).toContain("hasSettings={tabs.some((t) => t.id === 'settings')}");
    expect(source('components/PatchBarMenu.svelte')).toContain('{#if hasSettings}');
  });

  it('pins the tabs to the foot at the quilt rail\'s breakpoint and height', () => {
    // Liquid Textile's tab bar: fixed to the foot at 768px, --lt-tabbar-h
    // tall, the height SocialShell's rail is given there.
    expect(shell).toContain('class:lt-tabbar={tabBar}');
    expect(shell).toContain('const tabBar = $derived(barTabs.length >= 2 && barTabs.length <= 5);');
    const lt = source('vendor/liquid-textile/foundation.css');
    expect(lt).toMatch(/@media \(max-width: 768px\) \{\s*\.lt-tabbar,[\s\S]*?position: fixed;[\s\S]*?height: calc\(var\(--lt-tabbar-h\)/);
  });

  it('draws no bar for a single tab, and clears the bar only when there is one', () => {
    expect(shell).toContain('class:single={barTabs.length < 2}');
    expect(shell).toContain('class:over-tab-bar={tabBar}');
  });

  it('lifts the sticky vote bar above whichever tab bar is at the foot', () => {
    // .lt-action-bar sits on --lt-chrome-bottom, which each bar sets.
    expect(source('components/StickyVoteBar.svelte')).toContain('lt-action-bar');
    expect(source('vendor/liquid-textile/foundation.css')).toMatch(/html:has\(\.lt-tabbar:not\(\[hidden\]\)\) \{\s*--lt-chrome-bottom:/);
  });
});

describe('the way up from a workspace page with no section list on screen', () => {
  it('goes to the section list a detail page belongs to', async () => {
    const { workspaceUpLink } = await import('../lib/patchWorkspace.js');
    expect(workspaceUpLink('governanceProposal', 'p')).toEqual({ href: '/patches/p/governance/proposals', label: 'Proposals' });
    expect(workspaceUpLink('governanceProposalNew', 'p').href).toBe('/patches/p/governance/proposals');
    expect(workspaceUpLink('governanceDocDetail', 'p')).toEqual({ href: '/patches/p/governance/docs', label: 'Documents' });
    expect(workspaceUpLink('governanceRulesPropose', 'p').href).toBe('/patches/p/governance/docs');
    expect(workspaceUpLink('patchNotice', 'p')).toEqual({ href: '/patches/p/noticeboard', label: 'Noticeboard' });
  });

  it('is nothing on a section page, whose own list is the way around', async () => {
    const { workspaceUpLink } = await import('../lib/patchWorkspace.js');
    for (const r of ['governanceHub', 'governanceProposals', 'governanceDocs', 'governanceRecord', 'patchMembers', 'patchEvents', 'patchNoticeboard', 'patchSettingsInfo']) {
      expect(workspaceUpLink(r, 'p')).toBeNull();
    }
  });

  it("opens the phone's patch bar, preferring a shell's own link, then a linked breadcrumb", () => {
    const shell = source('components/PatchShell.svelte');
    expect(shell).toContain("setContext('workspaceUp'");
    expect(shell.indexOf('if (registeredUp) return registeredUp;')).toBeLessThan(shell.indexOf('breadcrumbExtra.filter((seg) => seg.href)'));
    expect(shell).toMatch(/<PatchBarMenu[\s\S]*\{upLink\}/);
    expect(source('components/PatchBarMenu.svelte')).toContain("let back = $derived(upLink || { href: '/', label: getInstanceName() });");
    expect(source('App.svelte')).toContain('up={workspaceUpLink(routeName, routeParams.slug)}');
  });

  it('Patch Settings hands its back link to that row instead of drawing it in the page', () => {
    const settings = source('components/SettingsShell.svelte');
    expect(settings).toContain("getContext('workspaceUp')");
    expect(settings).toContain('{#if indexHref && !workspaceUp}');
  });
});

describe('on a phone the patch name is the menu', () => {
  const shell = source('components/PatchShell.svelte');
  const bar = source('components/PatchBarMenu.svelte');
  const rel = source('components/PatchRelationship.svelte');

  it('puts the patch bar in the global bar and drops the crumb and cluster row below 768px', () => {
    expect(shell).toMatch(/<GlobalBar>\s*\{#snippet leading\(\)\}/);
    expect(shell).toMatch(/\.crumb-group,\s*\.workspace-cluster \{\s*display: none;/);
    // The bar used to hide its "+" here (`patchContext`) to give the patch
    // name the width. There is no "+" in the bar at any width now (GitHub
    // issue 582), so the name has that room without a special case, and
    // creating an event for this patch is still the sheet's.
    const globalBar = source('components/GlobalBar.svelte');
    expect(globalBar).not.toMatch(/patchContext\s*=/);
    expect(globalBar).not.toContain('patch-context');
    expect(globalBar).not.toContain('bar-new-btn');
  });

  it("keeps a visitor's next rung in the sheet, not in the bar or a strip", () => {
    expect(bar.slice(0, bar.indexOf('{#if sheetOpen}'))).not.toContain('<PatchRelationship');
    expect(shell).not.toContain('visitor-rung');
    expect(rel).not.toContain("mode === 'primary'");
  });

  it('puts standing, the public profile, posting, subscribing and reporting in the sheet', () => {
    const sheet = bar.slice(bar.indexOf('<dialog\n  class="lt-sheet patch-sheet"'));
    expect(sheet).toMatch(/<PatchRelationship[\s\S]*size="sm"/);
    expect(sheet).toContain('View the public profile');
    expect(sheet).toContain("{postingRight === 'direct' ? 'New event' : 'Suggest an event'}");
    expect(sheet).toContain('Subscribe');
    expect(sheet).toContain('Report');
  });
});
