/**
 * The patch profile is a window, not a lobby (docs/adr/042).
 *
 * eventPostingRight is a pure function and is tested as one. The rest is
 * asserted against source text — there is no Svelte render library in this
 * project (see router.test.js, onboarding-workspace-surfaces.test.js).
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { eventPostingRight } from '../lib/patchWorkspace.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('eventPostingRight names the outcome, not the patch state', () => {
  const unclaimed = { signedIn: true, isUnclaimed: true, submissionsEnabled: true };

  it('offers nothing to signed-out or banned visitors', () => {
    expect(eventPostingRight({ signedIn: false })).toBe('none');
    expect(eventPostingRight({ signedIn: true, isBanned: true })).toBe('none');
  });

  // The bug this replaces: the old check short-circuited on isUnclaimed
  // before considering direct-post rights, so these two were offered a
  // review queue they bypass (events.go).
  it('lets the instance admin and trusted contributors post directly to an unclaimed patch', () => {
    expect(eventPostingRight({ ...unclaimed, isInstanceAdmin: true })).toBe('direct');
    expect(eventPostingRight({ ...unclaimed, viewerTrusted: true })).toBe('direct');
  });

  it('sends everyone else on an unclaimed patch through review', () => {
    expect(eventPostingRight(unclaimed)).toBe('suggest');
  });

  it('honours the instance-wide submissions switch', () => {
    expect(eventPostingRight({ ...unclaimed, submissionsEnabled: false })).toBe('none');
  });

  it('lets members and admins post directly to an active patch', () => {
    expect(eventPostingRight({ signedIn: true, isMemberOrAdmin: true })).toBe('direct');
  });

  // Following is frictionless and grants no write rights. The server used
  // to call userHasMembership here, which counts followers too, so a
  // follower's event published straight to the calendar.
  it('sends a follower through review like any other visitor', () => {
    expect(eventPostingRight({
      signedIn: true, isMemberOrAdmin: false, submissionsEnabled: true, acceptSuggestions: true,
    })).toBe('suggest');
    expect(eventPostingRight({
      signedIn: true, isMemberOrAdmin: false, submissionsEnabled: true, acceptSuggestions: false,
    })).toBe('none');
  });

  it('offers a stranger the suggestion door only where the patch opted in', () => {
    const base = { signedIn: true, submissionsEnabled: true };
    expect(eventPostingRight({ ...base, acceptSuggestions: true })).toBe('suggest');
    expect(eventPostingRight({ ...base, acceptSuggestions: false })).toBe('none');
  });
});

describe('PatchProfile', () => {
  // The profile's rendering is three files since docs/adr/094 — a page,
  // a head and its glimpses — so the window's rules are asserted against
  // all of it, not against whichever third a line happens to live in.
  const src = ['pages/PatchProfile.svelte', 'components/PatchProfileHead.svelte', 'components/PatchProfileGlimpses.svelte', 'components/PatchGlimpseMembers.svelte'].map(source).join('\n');

  it('carries no door named for the container — Manage and Governance pills are gone', () => {
    expect(src).not.toMatch(/>\s*Manage\s*</);
    expect(src).not.toMatch(/class="lt-btn lt-btn-secondary"[^>]*>\s*Governance\s*</);
  });

  it('holds exactly one control: the relationship row', () => {
    expect(src).toContain('<PatchRelationship');
    // Report, Subscribe and the workspace fallback live in the overflow.
    expect(src).toContain('<PatchOverflow');
    expect(src).not.toContain('<ReportButton');
  });

  it("clips the cover's fabric, never the band, so the overflow menu can hang below it", () => {
    // The menu opens downward from the cover's corner; a clip on the band
    // cut it off at the cover's foot, leaving one item of the list visible.
    const head = source('components/PatchProfileHead.svelte');
    const band = head.match(/\n {2}\.profile-cover \{[^}]*\}/)[0];
    expect(band).not.toMatch(/overflow:/);
    expect(head).toMatch(/\.cover-fabric \{[^}]*overflow: hidden;/);
    expect(head).toMatch(/<div class="cover-fabric">\s*<PatchCover/);
  });

  it('navigates instead of opening modals — the windows are not painted shut', () => {
    expect(src).not.toContain('<Modal');
    expect(src).not.toMatch(/modalType/);
    expect(src).toMatch(/governance\/docs\/\$\{doc\.id\}/);
    expect(src).toMatch(/governance\/\$\{proposal\.id\}/);
  });

  it('gives every room a glimpse whose heading is its door', () => {
    for (const room of ['events', 'members', 'governance']) {
      expect(src).toMatch(new RegExp(`class="section-title" href="/patches/\\{slug\\}/${room}"`));
    }
  });

  it('gives the room with no glimpse a named door, for admins only', () => {
    // Settings previews nothing, so it cannot be entered through a glimpse
    // the way every other room is. The door names the room, which is the
    // test docs/adr/042 set — `Manage` named the container and failed it.
    expect(src).toMatch(/\{#if isAdmin\}[\s\S]{0,400}href="\/patches\/\{slug\}\/settings"[\s\S]{0,200}>Settings</);
  });

  it('shows the members glimpse the page never had (docs/adr/006)', () => {
    expect(src).toMatch(/api\(`nodes\/\$\{slug\}\/members\?limit=\d+`\)/);
    expect(src).toContain('class="member-list"');
  });

  it('renders a glimpse when its room has content, or the viewer may act in it, or has standing', () => {
    expect(src).toMatch(/showEvents = \$derived\(recentEvents\.length > 0 \|\| hasStanding/);
    expect(src).toMatch(/showMembers = \$derived\(!isUnclaimed &&/);
    expect(src).toMatch(/postingRight !== 'none'/);
  });

  it('keeps governance and members off unclaimed patches (docs/adr/039)', () => {
    expect(src).toMatch(/canSeeGovernance = \$derived\(\s*!isUnclaimed/);
    expect(src).toMatch(/showMembers = \$derived\(!isUnclaimed/);
  });

  it('states the unclaimed fact as a header line, with the claim a quiet button under it', () => {
    expect(src).toMatch(/class="provenance-link"[^>]*>Unclaimed<\/a>/);
    expect(src).toContain('class="state-notice"');
    // Not a competing primary button any more.
    expect(src).not.toMatch(/lt-btn-primary[^>]*>\s*Claim this patch/);
  });

  it('states where the listing came from, at the weight of the state and not the act', () => {
    // Provenance is the half the page cannot show on its own: "no one runs
    // this" says nobody is in charge, not that the community put the listing
    // here (About, "Where patches come from").
    expect(src).toContain('Submitted by the community.');
    expect(src).toMatch(/class="provenance-link"[^>]*>/);
    // Muted and underlined, so the claim link stays the only bright thing on
    // the line — a fact styled like an act is what docs/adr/042 removed.
    expect(src).toMatch(/\.state-notice \.provenance-link \{[^}]*color: inherit/);
  });

  it('offers an instance admin the claim like anyone, and the queue only when a claim is waiting', () => {
    const actions = src.slice(src.indexOf('<p class="state-actions">'), src.indexOf('<TellTheOwner'));
    // The claim is not behind an admin check any more: an admin can run a place too.
    expect(actions).toMatch(/^<p class="state-actions">\s*\{#if hasOpenClaim\}/);
    expect(actions).toMatch(/\{#if isAdmin && pendingClaims > 0\}[\s\S]{0,200}\/admin\/review\/claims/);
    expect(src).toContain('pendingClaims: data.pending_claims || 0');
  });

  it('derives standing from the membership role, never from instance-admin power', () => {
    expect(src).toMatch(/hasStanding = \$derived\(\['follower', 'member', 'admin'\]\.includes\(membershipRole\)\)/);
  });
});

describe('PatchRelationship', () => {
  const src = source('components/PatchRelationship.svelte');

  it('puts the exit inside the standing control, never beside it', () => {
    // The menu holds Settings and Notifications too now (F-026), with the
    // exit last, so the window reaches past them to the closing tag.
    expect(src).toMatch(/standing-menu" bind:this=\{menuEl\}>[\s\S]{0,500}onclick=\{handleLeave\}[^>]*>\{standing\.exit\}<\/button>\s*<\/div>/);
    expect(src).not.toMatch(/class="lt-btn[^"]*"[^>]*onclick={handleLeave}/);
  });

  it('states standing at rest for follower, member and admin alike', () => {
    expect(src).toContain("label: 'Following'");
    expect(src).toContain("label: 'Member'");
    expect(src).toContain("label: 'Admin'");
  });

  it('makes Follow the stranger primary and the membership rung secondary', () => {
    expect(src).toMatch(/class="lt-btn lt-btn-primary \{btnSize\}" onclick={handleFollow}/);
    expect(src).toMatch(/standing \? 'lt-btn-primary' : 'lt-btn-secondary'/);
  });

  it('drops the membership rung where the server would refuse it', () => {
    // Three refusals, all from memberships.go: an unclaimed patch takes
    // followers only, invite_only rejects the request outright, and a
    // request already pending comes back 409. The last one is why the row
    // needs `requestPending` at all — membership_role is set only for an
    // active row, so a pending request looks like a stranger from here.
    expect(src).toMatch(/!isUnclaimed &&/);
    expect(src).toMatch(/!awaiting &&/);
    expect(src).toMatch(/node\?\.membership_policy !== 'invite_only'/);
  });

  it('states a request already made rather than offering to make it again', () => {
    expect(src).toMatch(/awaiting = \$derived\(requestPending && !isBanned\)/);
    expect(src).toMatch(/\{#if awaiting\}/);
    expect(src).toMatch(/>Membership requested</);
  });

  it('shows a request beside the standing, not in place of it', () => {
    // docs/adr/2026-12-02-a-request-sits-beside-a-follow.md: a follower
    // who asked is still following. The request control is its own block
    // after the standing/Follow chain, so it renders with either, and it
    // has its own menu element because both menus can be on the page.
    const chainEnd = src.indexOf('{/if}', src.indexOf('onclick={handleFollow}'));
    const request = src.indexOf('{#if awaiting}');
    expect(chainEnd).toBeGreaterThan(-1);
    expect(request).toBeGreaterThan(chainEnd);
    expect(src).toMatch(/use:ltMenu=\{\{ list: requestMenuEl \}\}/);
    expect(src).toMatch(/bind:this=\{requestMenuEl\}/);
  });

  it('is told about the request by both surfaces that mount it', () => {
    // The node payload does not carry a pending request, so each mount
    // reads the viewer's own memberships and passes it in. Refreshing only
    // the node after a join would leave the row offering to join again.
    for (const host of ['components/PatchProfileHead.svelte', 'components/PatchShell.svelte']) {
      const h = source(host);
      expect(h).toContain('getPendingMembershipSlugs');
      expect(h).toMatch(/requestPending = \$derived\(getPendingMembershipSlugs\(\)\.has\(slug\)\)/);
      expect(h).toMatch(/\{requestPending\}/);
      expect(h).toMatch(/onChanged=\{reloadStanding\}/);
      expect(h).toMatch(/Promise\.all\(\[loadNode\(\), loadMemberships\(\)\]\)/);
    }
  });

  it('never says "Join" for a patch — that word belongs to joining the quilt', () => {
    expect(src).not.toMatch(/>Join</);
  });
});

describe('PatchOverflow', () => {
  const src = source('components/PatchOverflow.svelte');

  it('brings the per-patch feeds to the public page', () => {
    // The rows themselves moved into SubscribeFeeds (docs/adr/059) so the
    // profile and the Events tab can't drift; the gate stayed here.
    expect(src).toContain('<SubscribeFeeds {slug} />');
    expect(src).toMatch(/feedAvailable = \$derived\(node\?\.visibility === 'public'\)/);
    const feeds = source('components/SubscribeFeeds.svelte');
    expect(feeds).toMatch(/events\.ics/);
    expect(feeds).toMatch(/events\.rss/);
  });

  it('carries the workspace fallback for people with standing only', () => {
    expect(src).toContain('Workspace view');
    expect(src).toMatch(/canEnterWorkspace = \$derived\(hasStanding \|\| isAdmin\)/);
  });

  it('sends an unclaimed patch to its events calendar, which is its workspace root', () => {
    expect(src).toMatch(/isUnclaimed \? 'events' : 'governance'/);
  });

  // The signed-in test goes through the visitor preview now (F-126):
  // reporting is a signed-in act, so it is not on the menu a visitor sees,
  // so it is not on the menu a preview of that shows. The property this
  // holds — signed in, and not one of the people who run the patch — is
  // unchanged.
  it('homes Report, and hides it from the people who run the patch', () => {
    expect(src).toMatch(/canReport = \$derived\(signedInForPatchView\(isLoggedIn\(\)\) && !isAdmin/);
  });

  // Opening the report modal closes the menu. Mounted inside it, the modal
  // would be destroyed by the very click that opened it.
  it('mounts the report modal outside the menu it is triggered from', () => {
    const menuStart = src.indexOf('bind:this={menuEl}');
    const menuEnd = src.indexOf('Mounted outside the menu');
    expect(menuStart).toBeGreaterThan(-1);
    expect(menuEnd).toBeGreaterThan(menuStart);
    expect(src.slice(menuStart, menuEnd)).not.toContain('<ReportButton');
    expect(src).toMatch(/variant="headless"[\s\S]{0,40}bind:open={reportOpen}/);
  });
});
