/**
 * Trust is given by whoever would have reviewed
 * (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
 *
 * An active patch's own admins may let a named person post events there
 * without review. This file holds the frontend half: who the form and the
 * patch's surfaces treat as posting directly, where the grant is offered and
 * taken back, the page that answers "how do I add this patch's events
 * without review", and the ways into it.
 *
 * eventPostingRight is a pure function and is called. Everything else is
 * source text — there is no Svelte render library in this project.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { eventPostingRight } from '../lib/patchWorkspace.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const form = source('pages/EventForm.svelte');
const app = source('App.svelte');
const contribute = source('pages/PatchContribute.svelte');
const join = source('components/JoinToPost.svelte');
// The review queue moved to SuggestedEvents.svelte; the assertions read both files.
const eventsTab = source('pages/PatchEvents.svelte') + source('components/SuggestedEvents.svelte');
const membersSettings = source('pages/PatchSettingsMembers.svelte');
const head = source('components/PatchProfileHead.svelte');
const eventPage = source('pages/EventDetail.svelte');
const authStore = source('stores/auth.svelte.js');

describe('a patch’s grant posts directly (decisions 2 and 10)', () => {
  const stranger = { signedIn: true, acceptSuggestions: true };

  it('on an active patch, viewer_trusted posts directly', () => {
    expect(eventPostingRight({ ...stranger })).toBe('suggest');
    expect(eventPostingRight({ ...stranger, viewerTrusted: true })).toBe('direct');
  });

  it('a patch that has moved still takes its trusted contributors’ events', () => {
    expect(eventPostingRight({ ...stranger, hasMoved: true })).toBe('none');
    expect(eventPostingRight({ ...stranger, hasMoved: true, viewerTrusted: true })).toBe('direct');
  });

  it('a ban still closes the door, grant or no grant', () => {
    expect(eventPostingRight({ ...stranger, viewerTrusted: true, isBanned: true })).toBe('none');
  });
});

describe('the event form treats a grant holder as somebody outside the room', () => {
  it('lets them make an event repeat on an active patch', () => {
    expect(form).toMatch(/return role === 'member' \|\| role === 'admin' \|\| hostingViewerTrusted;/);
  });

  it('offers no tier but public, which is what the server keeps (decision 3)', () => {
    expect(form).toMatch(
      /let onPatchGrant = \$derived\.by\(\(\) => \{[\s\S]{0,220}return hostingViewerTrusted && role !== 'member' && role !== 'admin';/
    );
    expect(form).toMatch(/hostingPatch\.status !== 'active' \|\| isAdmin\(\)\) return false;/);
  });

  it('reads the patches that gave the grant apart from the ones a person speaks for', () => {
    expect(authStore).toMatch(/export function getPatchTrustedOn\(\) \{\s*return user\?\.patch_trusted_on \|\| \[\];/);
    // speaksFor is the link handshake's standing and stays unclaimed-only:
    // a patch's grant opens posting your own events and nothing else.
    const speaksFor = form.match(/function speaksFor\([\s\S]*?\n  \}/)[0];
    expect(speaksFor).toContain("if (status !== 'unclaimed') return false;");
    expect(speaksFor).not.toContain('patchTrustedSlugs');
  });
});

describe('the suggest form offers membership by the patch’s policy (decision 6)', () => {
  it('shows it exactly where an event is about to queue for a patch’s admins', () => {
    expect(form).toMatch(
      /let showJoinToPost = \$derived\(\s*!isEdit && !!hostingPatch && hostingPatch\.status === 'active' && willReview\s*\)/
    );
    expect(form).toMatch(/\{:else if showJoinToPost\}[\s\S]{0,420}<JoinToPost/);
    expect(form).toMatch(/membershipPolicy=\{hostingMembershipPolicy\}/);
    expect(form).toMatch(/hostingMembershipPolicy = node\.membership_policy \|\| ''/);
  });

  it('becomes a member’s form the moment a join lands, without losing the draft', () => {
    // The sheet opens over the form, and the form re-reads its own roles.
    expect(form).toMatch(/onChanged=\{loadActiveRoles\}/);
    expect(join).toContain("import JoinSheet from './JoinSheet.svelte'");
  });

  it('says one line per policy, and nothing on an invite-only patch', () => {
    expect(join).toContain('Members post events directly.');
    expect(join).toMatch(/\{isOpen \? `Join \$\{patchName\}\.` : 'Ask to join\.'\}/);
    expect(join).toMatch(/let isOpen = \$derived\(membershipPolicy === 'open'\)/);
    expect(join).toMatch(/let isApproval = \$derived\(membershipPolicy === 'approval_required'\)/);
    expect(join).toMatch(/\{:else if isOpen \|\| isApproval\}/);
  });

  it('uses the existing join, and says so the way the patch page does', () => {
    expect(join).toMatch(/api\(`nodes\/\$\{slug\}\/join`, \{\s*method: 'POST',/);
    // And carries the sheet's listing choice, as the patch page's join does
    // (docs/adr/2026-12-07-joining-says-where-you-are-listed.md): a join
    // from here must not list somebody who unticked it.
    expect(join).toMatch(/async function handleJoin\(message, listed = true\)/);
    expect(join).toMatch(/body: message \? \{ message, visible: listed \} : \{ visible: listed \},/);
    expect(join).toContain("result.status === 'pending' ? 'Membership request sent' : 'You are now a member'");
    expect(join).toMatch(/await loadMemberships\(\);\s*await onChanged\(\);/);
  });

  it('knows a request already waiting and an invitation already made', () => {
    expect(join).toContain('Your request to join is waiting');
    expect(join).toContain("You've been invited to join.");
  });
});

describe('the review card offers the grant, and membership beside it (decision 6)', () => {
  it('only to the patch’s own admins, never on an unclaimed patch', () => {
    expect(eventsTab).toMatch(/let canGiveTrust = \$derived\(patch\.value\.isAdmin === true && !isUnclaimed\)/);
  });

  it('as an unchecked line naming the person, for a suggester with no standing', () => {
    expect(eventsTab).toMatch(/\{#if canGiveTrust && sub\.submitter_standing === 'none' && decliningId !== sub\.id\}/);
    expect(eventsTab).toContain('Let {submitterName(sub)} post events here without review');
    expect(eventsTab).toMatch(/checked=\{trustOffer\[sub\.id\] === true\}/);
    expect(eventsTab).toMatch(/let trustOffer = \$state\(\{\}\)/);
  });

  it('sends grant_trust with an approval and nothing else', () => {
    expect(eventsTab).toMatch(
      /if \(action === 'approve' && canGiveTrust && trustOffer\[id\]\) body\.grant_trust = true;/
    );
  });

  it('says what the approval also did', () => {
    expect(eventsTab).toMatch(/res\?\.trust === 'granted' && reviewed/);
    expect(eventsTab).toContain('now posts here without review.');
  });

  it('puts Invite to join beside it, which is the existing invitation', () => {
    expect(eventsTab).toMatch(/>Invite to join<\/button>/);
    expect(eventsTab).toMatch(
      /api\(`nodes\/\$\{slug\}\/invitations`, \{ method: 'POST', body: \{ username: sub\.submitter_username \} \}\)/
    );
  });
});

describe('Patch Settings lists trusted contributors and takes the grant back (decision 8)', () => {
  it('reads the patch’s own list, and reads a refusal as an empty one', () => {
    expect(membersSettings).toMatch(/api\(`nodes\/\$\{slug\}\/trusted-contributors`\)/);
    expect(membersSettings).toMatch(/async function loadTrusted\(\) \{[\s\S]{0,200}\} catch \{\s*trusted = \[\];/);
    expect(membersSettings).toMatch(/loadBannedMembers\(\);\s*loadTrusted\(\);/);
  });

  it('shows the section only when there is somebody in it', () => {
    expect(membersSettings).toMatch(/\{#if trusted\.length > 0\}[\s\S]{0,120}>Trusted contributors<\/h3>/);
    expect(membersSettings).toContain('They post their own events here without review. They are not members.');
  });

  it('removes with a DELETE and offers the invitation on the same row', () => {
    expect(membersSettings).toMatch(
      /api\(`nodes\/\$\{slug\}\/trusted-contributors\/\$\{userId\}`, \{ method: 'DELETE' \}\)/
    );
    expect(membersSettings).toMatch(/onclick=\{\(\) => inviteFollower\(person\.username\)\}[\s\S]{0,80}>Invite to join<\/button>/);
    expect(membersSettings).toMatch(/onclick=\{\(\) => removeTrust\(person\.user_id\)\}[\s\S]{0,100}>Remove<\/button>/);
  });
});

describe('the ask has a page per patch (decision 11)', () => {
  it('is a route inside the patch shell, public, with a tab id of its own', () => {
    expect(source('lib/appRoutes.js')).toContain("addRoute('/patches/:slug/contribute', 'patchContribute');");
    expect(app).toMatch(/patchShellRoutes = new Set\(\[\s*'claimPatch', 'patchContribute',/);
    expect(app).toMatch(/if \(name === 'patchContribute'\) return 'contribute';/);
    expect(app).toMatch(/\{:else if routeName === 'patchContribute'\}\s*<PatchContribute \/>/);
    // Not behind sign-in: a signed-out reader gets the explanation too.
    const gate = app.match(/let authRequired = \$derived\(\s*\[[\s\S]*?\]/)[0];
    expect(gate).not.toContain("'patchContribute'");
    // And a person with no memberships is not bounced to orientation.
    expect(app).toMatch(/if \(!\[[^\]]*'patchContribute'[^\]]*\]\.includes\(routeName\)/);
  });

  it('keeps one heading and answers by the patch’s state', () => {
    expect(contribute).toContain('<h1>Add events to {node.name} without review</h1>');
    expect(contribute).toMatch(/\{#if unclaimed\}[\s\S]+?\{:else\}\s*<p class="lt-muted">Members of \{node\.name\} post events directly\.<\/p>/);
  });

  it('on an unclaimed patch: the ask for this patch, with no scope picker', () => {
    expect(contribute).toMatch(/<TrustAsk page patch=\{trustPatch\} bind:canAsk=\{trustCanAsk\} \/>/);
    expect(contribute).not.toContain('TrustScopePicker');
    expect(contribute).toContain('A trusted contributor here can:');
    for (const can of ['Post events directly', 'Make an event repeat', 'Upload events from a spreadsheet', 'Attach a calendar feed']) {
      expect(contribute).toContain(`<li>${can}</li>`);
    }
  });

  it('tells somebody who already posts here so, and hands them the form', () => {
    expect(contribute).toMatch(/\{#if isAdmin\(\) \|\| viewerTrusted\}/);
    expect(contribute).toContain("You're a trusted contributor here");
    expect(contribute).toContain('Your events appear without review.');
    expect(contribute).toMatch(/href=\{addPath\}[^>]*>Add an event<\/a>/);
  });

  it('a signed-out reader gets the same explanation and a way in', () => {
    expect(contribute).toMatch(/\{#if !isLoggedIn\(\) \|\| trustCanAsk\}/);
    expect(contribute).toMatch(/href=\{signInHref\}[^>]*>Sign in to ask<\/a>/);
    expect(contribute).toContain('Run this place? <a href={claimPath}');
  });

  it('on an active patch: joining by policy, and the truth about an invite-only one', () => {
    expect(contribute).toMatch(/<JoinToPost\s+page/);
    expect(contribute).toMatch(/\{:else if node\.membership_policy === 'invite_only'\}/);
    expect(contribute).toContain('adds members by invitation. You can still suggest an event, and its admins review it.');
    expect(join).toContain('<p>Anyone can join.</p>');
    expect(join).toContain('<p>Its admins approve new members.</p>');
  });
});

describe('the ways into the page', () => {
  it('the unclaimed patch page, beside "It’s mine", for somebody the grant does not already reach', () => {
    expect(head).toMatch(
      /\{#if !isAdmin && !viewerTrusted\}\s*<a [^>]*href="\/patches\/\{slug\}\/contribute"[^>]*>I post its events<\/a>/
    );
    expect(head).toMatch(/let viewerTrusted = \$derived\(loaded\?\.viewerTrusted === true\)/);
  });

  it('the events tab, for somebody whose event would be reviewed', () => {
    expect(eventsTab).toMatch(
      /\{:else if postingRight === 'suggest'\}[\s\S]{0,420}Add events here often\?\s*<a href="\/patches\/\{slug\}\/contribute"[\s\S]{0,120}>Skip the review\.<\/a>/
    );
  });

  it('the event a suggester lands on when their suggestion is approved', () => {
    expect(eventPage).toMatch(/let showSkipReview = \$derived\(/);
    expect(eventPage).toMatch(/event\.created_by === getUser\(\)\.id && !imported/);
    expect(eventPage).toMatch(/&& !isAdmin\(\) && event\.viewer_trusted !== true/);
    expect(eventPage).toMatch(
      /\{#if showSkipReview\}[\s\S]{0,160}Add events here often\?\s*<a href="\/patches\/\{event\.node_slug\}\/contribute"/
    );
  });
});

describe('the event page lets a grant holder edit what they posted', () => {
  it('while it is public, which is all the server opens', () => {
    expect(eventPage).toMatch(/\|\| \(event\.viewer_trusted === true && event\.visibility === 'public'\)/);
    expect(eventPage).toMatch(
      /return role === 'admin' \|\| \(mine && \(role === 'member' \|\| \(event\.viewer_trusted === true && event\.visibility === 'public'\)\)\);/
    );
  });
});
