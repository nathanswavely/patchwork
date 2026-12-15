/**
 * Membership invitations (docs/adr/098).
 *
 * An invite-only patch had no door: JoinNode refuses on invite_only and no
 * route added a member, so a person told "you're in" saw only Follow. An
 * admin now invites by username and the person accepts or declines. Until
 * they answer the row is status 'invited', which is not membership
 * anywhere — not in the store's roles, not in the zero-memberships
 * onboarding redirect, not in My Patches.
 *
 * The store half runs the module; the component half asserts against
 * source text, because there is no Svelte render library in this project.
 */
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { patchSettingsMembersSource } from './patchSettingsMembersSource.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const memberships = [
  { node_slug: 'the-selvage', role: 'admin', status: 'active', joined_at: '2026-01-02T00:00:00Z' },
  { node_slug: 'quarry-house', role: 'member', status: 'pending', joined_at: '2026-01-05T00:00:00Z' },
];
const invitations = [
  { node_slug: 'the-choir', node_name: 'The Choir', status: 'invited', invited_at: '2026-01-06T00:00:00Z' },
];

describe('memberships store — an invitation is not a membership', () => {
  let store;

  beforeEach(async () => {
    vi.resetModules();
    vi.doMock('../lib/api.js', () => ({
      api: async (path) => (path === 'users/me/invitations' ? { items: invitations } : { items: memberships }),
    }));
    store = await import('../stores/memberships.svelte.js');
    await store.loadMemberships();
  });

  it('keeps invitations out of getMemberships(), which every "my patches" surface counts', () => {
    // App.svelte's onboarding redirect fires on getMemberships().length === 0;
    // a person with one invitation and no memberships must still be sent
    // to onboarding, not shown a My Patches with a patch they are not in.
    const slugs = store.getMemberships().map((m) => m.node_slug);
    expect(slugs).toEqual(['the-selvage', 'quarry-house']);
    expect(slugs).not.toContain('the-choir');
  });

  it('reports no role for an invited patch', () => {
    expect(store.getMembershipRoles().has('the-choir')).toBe(false);
    expect(store.getPendingMembershipSlugs().has('the-choir')).toBe(false);
  });

  it('exposes the invitation by name, for the relationship row alone', () => {
    expect(store.getInvitedMembershipSlugs().has('the-choir')).toBe(true);
    expect(store.getInvitedMembershipSlugs().has('the-selvage')).toBe(false);
    expect(store.getInvitations()).toHaveLength(1);
  });

  it('clears invitations on logout with the rest', () => {
    store.clearMemberships();
    expect(store.getInvitedMembershipSlugs().size).toBe(0);
    expect(store.getInvitations()).toEqual([]);
  });

  it('does not mistake a stubbed me/nodes payload for invitations', async () => {
    // A stub that answers every path with the same rows — the shape of
    // every other test's mock — must not turn a membership into an invite.
    vi.resetModules();
    vi.doMock('../lib/api.js', () => ({ api: async () => ({ items: memberships }) }));
    const s = await import('../stores/memberships.svelte.js');
    await s.loadMemberships();
    expect(s.getInvitedMembershipSlugs().size).toBe(0);
  });
});

describe('PatchRelationship — the invited state offers Accept and Decline instead of Follow', () => {
  const src = source('components/PatchRelationship.svelte');

  it('takes an invited prop and derives a state that is not standing', () => {
    expect(src).toMatch(/invited = false,/);
    // Withheld only from a member or admin: a follower's invitation sits
    // beside the follow (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md).
    expect(src).toMatch(
      /let invitedHere = \$derived\(\s*invited && membershipRole !== 'member' && membershipRole !== 'admin' && !isBanned && !hasMoved\s*\)/
    );
    expect(src).not.toMatch(/invited && !standing/);
  });

  it('shows Follow only to somebody with no standing and no invitation', () => {
    expect(src).toContain('{:else if !invitedHere && !hasMoved}');
  });

  it('renders the answers after the standing control, so a follower sees Following beside them', () => {
    const standingBranch = src.indexOf('{#if standing}');
    const invitedBlock = src.indexOf('{#if invitedHere}');
    expect(standingBranch).toBeGreaterThan(-1);
    expect(invitedBlock).toBeGreaterThan(standingBranch);
    // Its own block, not an {:else} of the standing control: the two
    // render together for a follower.
    expect(src).not.toContain('{:else if invitedHere}');
    // Names the inviter when the invitation carries one (F-044), and keeps
    // the sentence that names nobody for one made before it was recorded.
    expect(src).toContain('`${inviterName} invited you to join`');
    expect(src).toContain(`"You've been invited to join"`);
    expect(src).toMatch(/onclick=\{handleAccept\}[^>]*>Accept</);
    expect(src).toMatch(/onclick=\{handleDecline\}[^>]*>Decline</);
  });

  it('posts to the invitation endpoints, never to join or leave', () => {
    expect(src).toMatch(/api\(`nodes\/\$\{slug\}\/invitations\/accept`, \{ method: 'POST' \}\)/);
    expect(src).toMatch(/api\(`nodes\/\$\{slug\}\/invitations\/decline`, \{ method: 'POST' \}\)/);
  });

  it('withholds the membership rung while an invitation is open', () => {
    expect(src).toMatch(/let canBecomeMember = \$derived\([\s\S]*?!invitedHere &&[\s\S]*?\)/);
  });
});

describe('the relationship row is told about the invitation on both surfaces that mount it', () => {
  for (const rel of ['components/PatchProfileHead.svelte', 'components/PatchShell.svelte']) {
    it(`${rel} reads the store by name and passes invited`, () => {
      const src = source(rel);
      expect(src).toMatch(/getInvitedMembershipSlugs/);
      expect(src).toMatch(/let invited = \$derived\(getInvitedMembershipSlugs\(\)\.has\(slug\)\)/);
      expect(src).toMatch(/\{requestPending\}\s*\n\s*\{invited\}/);
    });
  }
});

describe('PatchSettingsMembers — the admin side', () => {
  const src = patchSettingsMembersSource();

  // The form moved into the Invite dialog, which this page and the Members
  // page both open (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).
  const dialog = source('components/InviteDialog.svelte');

  it('opens the Invite dialog, whose username form posts to the invitations route', () => {
    expect(src).toMatch(/<h3 class="section-heading">Invite a member<\/h3>/);
    expect(src).toContain('<InviteDialog');
    expect(dialog).toMatch(/<label class="invite-label" for="invite-username">Username<\/label>/);
    expect(dialog).toMatch(/api\(`nodes\/\$\{slug\}\/invitations`, \{ method: 'POST', body: \{ username: name \} \}\)/);
  });

  it('reads the invited list from the members payload and offers Rescind', () => {
    expect(src).toMatch(/invitedNow = d\?\.invited \|\| invitedNow/);
    expect(src).toMatch(/invited = invitedNow;/);
    expect(src).toMatch(/\{#each invited as person \(person\.user_id\)\}/);
    expect(src).toMatch(/label="Rescind"/);
    expect(src).toMatch(/api\(`nodes\/\$\{slug\}\/invitations\/\$\{userId\}`, \{ method: 'DELETE' \}\)/);
  });

  it('says what Invite does not do — it asks, it never admits', () => {
    expect(dialog).toMatch(/They're notified and join only if they accept\./);
    expect(src).toContain('Nobody joins until they accept.');
  });

  // docs/adr/117 refuses promoting a follower and says to invite them; the
  // follower's own row is where that advice is taken.
  it('offers Invite on a follower row that holds no invitation, and marks one that does', () => {
    const followers = src.slice(src.indexOf('{#each followers as follower (follower.user_id)}'));
    expect(followers).toContain('{#if invitedIds.has(follower.user_id)}');
    expect(followers).toMatch(/\{#if !invitedIds\.has\(follower\.user_id\) && follower\.username\}/);
    expect(followers).toMatch(/onclick=\{\(\) => inviteFollower\(follower\.username\)\}[\s\S]*?>Invite</);
    expect(src).toContain('let invitedIds = $derived(new Set(invited.map((p) => p.user_id)));');
  });

  it('invites a follower through the same route as the form, never the role dropdown', () => {
    const fn = src.slice(src.indexOf('async function inviteFollower'));
    expect(fn).toMatch(/api\(`nodes\/\$\{slug\}\/invitations`, \{ method: 'POST', body: \{ username \} \}\)/);
    expect(fn.slice(0, fn.indexOf('\n  }\n'))).not.toContain('/members/');
  });
});
