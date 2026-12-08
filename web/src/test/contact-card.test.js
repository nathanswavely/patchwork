/**
 * The contact card (docs/adr/083, superseding 080): the ways a person is
 * willing to be reached, kept once on the account as typed items and shared
 * one item into one patch at a time. Every assertion here is about an item
 * reaching exactly the room it was given to, and no further.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('Account settings: the card is items, and this page cannot grant', () => {
  const src = source('pages/AccountSettings.svelte');

  it('edits items through the item endpoints, not a whole-card object', () => {
    expect(src).toContain("api('users/me/contact-items'");
    expect(src).toMatch(/users\/me\/contact-items\/\$\{it\.id\}/);
    expect(src).not.toContain('contact_card:');
  });

  it('cannot grant from here — the only sharing action takes one back', () => {
    // docs/adr/083 decision 5: item-first writes may only reduce exposure.
    // Granting is patch-first, so this page must carry no picker of patches
    // and call nothing that adds a share.
    expect(src).toContain("contact-items/${it.id}/shares`, { method: 'DELETE' }");
    expect(src).not.toContain('contact-shares');
  });

  it('says the surface stopped, not that access was revoked', () => {
    // Unsharing stops the showing, not the knowing: anyone who already read
    // the value still has it, so no copy may promise otherwise.
    expect(src).toContain('No longer shown to');
  });

  it('tells the person nothing on the card is public, and sharing is per patch', () => {
    expect(src).toContain('Nothing here is public');
    expect(src).toContain('one patch at a\n        time');
    expect(src).toContain('Not shared with any patch');
  });

  it('keeps the contact email apart from the sign-in address', () => {
    expect(src).toContain('Separate from the address you sign in with. That one is never shared.');
  });
});

describe('You in this patch: sharing is patch-first, per item', () => {
  // The picker moved from the My Patches row into the per-patch sheet
  // (GitHub issue 567). The rule did not move: one patch, the whole set.
  const src = source('components/YouInPatchSheet.svelte');
  const page = source('pages/UserSettingsPatches.svelte');

  it('shares per item, into one patch, by replacing the whole set', () => {
    // docs/adr/083: PUT of the set, not a boolean per membership — and a
    // partial update of a disclosure set is a request to half-apply it.
    expect(src).toMatch(/nodes\/\$\{m\.node_slug\}\/contact-shares/);
    expect(src).toContain("method: 'PUT'");
    expect(src).toContain('body: { item_ids: sharingIds }');
    expect(src).not.toContain('share_contact');
    // One write path: the list that opens the sheet has none of its own.
    expect(page).not.toContain('contact-shares');
  });

  it('offers the control to admins and members only — followers are not in the room', () => {
    expect(src).toContain("let inRoom = $derived(m?.status === 'active' && (m?.role === 'member' || m?.role === 'admin'));");
    const contact = src.indexOf('Contact shared here');
    const gate = src.lastIndexOf('{#if inRoom}', contact);
    expect(gate).toBeGreaterThan(-1);
    // Nothing closes that gate between it and the control.
    expect(src.slice(gate, contact)).not.toMatch(/^    \{\/if\}/m);
  });

  it('warns that sharing reaches people who join later', () => {
    expect(src).toContain('including anyone who joins later');
  });
});

describe('Members room: the person card shows what the API sent', () => {
  const src = source('pages/PatchMembers.svelte');

  it('renders a person through the one person card, never inline', () => {
    // docs/adr/083 decision 7: one rendering of a person wherever they are
    // named. The list must not grow a second, list-only way to show items.
    expect(src).toContain('<PersonCard person={member} role={member.role} />');
    expect(src).not.toMatch(/href="tel:/);
    expect(src).not.toMatch(/href="mailto:/);
  });

  it('offers sharing to a member in the room who shares no card', () => {
    expect(src).toContain("let inRoom = $derived(membershipRole === 'member' || membershipRole === 'admin');");
    expect(src).toContain('let offerSharing = $derived(inRoom && !viewerSharesContact);');
  });

  it('asks the room, not the loaded page, who is sharing', () => {
    // Both facts used to be read off `members`, so a member on page 4 was
    // never offered the switch: their own row had not arrived to say they
    // were missing a card.
    expect(src).toContain('viewerSharesContact = !!data.viewer_shares_contact');
    expect(src).toContain('anyContact = !!data.any_contact_shared');
    expect(src).not.toContain('members.find(');
    expect(src).not.toContain('members.some(');
  });

  it('cannot grant from the members list — sharing is patch-first', () => {
    // Reading a list of people is not the moment anyone decides to be
    // reachable, so no write path lives here.
    expect(src).not.toContain('contact-shares');
    expect(src).not.toContain("method: 'PUT'");
  });
});

describe('Members room: the count is admins plus members, never followers', () => {
  const src = source('pages/PatchMembers.svelte');

  it('takes both counts from the server, never from the loaded page', () => {
    expect(src).toContain('memberCount = data.member_count');
    expect(src).toContain('followerCount = data.follower_count');
    // A paged listing counted client-side reports the page size as the
    // patch's size — the header said "20 members" of a patch with 60.
    expect(src).not.toMatch(/members\.filter\(.*\)\.length/);
    expect(src).not.toMatch(/\{members\.length\} members/);
  });

  it('follows next_cursor so a patch bigger than one page is reachable', () => {
    expect(src).toContain("nextCursor = data.next_cursor || ''");
    expect(src).toContain('loadMembers(nextCursor)');
    expect(src).toMatch(/members = after \? \[\.\.\.members, \.\.\.items\]/);
  });
});

describe('The profile is a window onto the room, never a wider one', () => {
  const src = source('pages/UserProfile.svelte');

  it('renders only what the server sent, and asks for nothing extra', () => {
    // The predicate lives in the API. If the page ever fetched contact data
    // on its own it would be deciding disclosure in the client.
    expect(src).toContain("$derived(profile?.contact || [])");
    expect(src).not.toMatch(/api\(['`][^'`]*contact/);
  });

  it('draws the items through the one rendering, not its own copy', () => {
    // docs/adr/083 decision 7: the profile is the person card at full page
    // size. It had grown a second copy of the kind map, the href builder and
    // the markup, and the copies had already drifted.
    expect(src).toContain('<ContactItems items={contact} />');
    expect(src).not.toMatch(/href="tel:|href="mailto:|contactHref|CONTACT_KIND_WORD/);
  });

  it('never names the patch an item came through', () => {
    // The granting membership may be private or hidden, and docs/adr/006
    // keeps those off this page — so the copy is audience-shaped, not
    // provenance-shaped.
    const start = src.indexOf('{#if contact.length > 0}');
    const section = src.slice(start, src.indexOf('</section>', start));
    expect(start).toBeGreaterThan(-1);
    expect(section).not.toMatch(/node_slug|node_name/);
    expect(src).toContain('Shared with people they organize with');
  });

  it('shows no heading at all to a visitor who shares no room', () => {
    // An empty "Reach them" section would tell the internet a card exists.
    expect(src).toContain('{#if contact.length > 0}');
  });
});

describe('The person card is one rendering, and follows the patch card', () => {
  const src = source('components/PersonCard.svelte');

  it('previews on point where there is a pointer, opens on tap where there is not', () => {
    // CONTEXT.md pairs this with the patch card deliberately: a second
    // gesture rule for the same job is how two surfaces stop agreeing.
    expect(src).toContain('let hasPointer = $derived(canHover());');
    expect(src).toMatch(/onmouseenter=\{\(\) => hasPointer && show\(\)\}/);
    expect(src).toContain('onclick={activate}');
    // Clicking with a pointer opens the person, not the card — the card is
    // already showing, and toggling would close what hovering just opened.
    expect(src).toMatch(/if \(hasPointer\) \{\s*openProfile\(e\);/);
  });

  it('opens on keyboard focus too — hover alone is mouse-only', () => {
    expect(src).toContain('onfocus={() => hasPointer && show()}');
    expect(src).toContain('aria-expanded={open}');
  });

  it('is worth opening for someone who shares nothing', () => {
    // The contact section is absent far more often than present, so the
    // card carries identity and standing regardless.
    expect(src).toContain('person-avatar');
    expect(src).toContain('person-handle');
    expect(src).toContain('View profile');
    expect(src).toContain('{#if items.length > 0}');
  });

  it('draws the items through the one rendering, not its own copy', () => {
    expect(src).toContain('<ContactItems {items} compact />');
    expect(src).not.toMatch(/href="tel:|href="mailto:|KIND_WORD|KIND_MARK/);
  });
});

describe('ContactItems is the one rendering of a shared item', () => {
  const src = source('components/ContactItems.svelte');
  const lib = source('lib/contactItems.js');

  it('takes no patch, so no surface can name one', () => {
    // docs/adr/083 decision 4. The component cannot disclose provenance it
    // is never handed — the invariant is structural, not a rule each caller
    // has to remember.
    expect(src).not.toMatch(/node_slug|node_name|node_id/);
    expect(src).toMatch(/let \{ items = \[\], compact = false \} = \$props\(\);/);
  });

  it('names the kind in words, not by glyph alone', () => {
    // The card used to word the icon sr-only, so a sighted low-vision reader
    // on a touch device got a 14px glyph and no name for it.
    expect(src).toContain('CONTACT_KIND_WORD[item.kind] || item.kind');
    expect(src).not.toMatch(/class="sr-only"/);
  });

  it('keeps the kind map and the href builder in one module', () => {
    expect(lib).toContain('export const CONTACT_KIND_WORD');
    expect(lib).toContain('export const CONTACT_KIND_MARK');
    expect(lib).toContain('export function contactHref');
    // A handle and a note have no scheme to dial.
    expect(lib).toMatch(/if \(item\.kind === 'phone'\)[\s\S]*if \(item\.kind === 'email'\)[\s\S]*return null;/);
  });

  it('is the only place these live', () => {
    for (const f of ['components/PersonCard.svelte', 'pages/UserProfile.svelte', 'pages/UserSettingsPatches.svelte']) {
      expect(source(f)).not.toMatch(/const (CONTACT_)?KIND_(WORD|MARK) =/);
    }
  });
});
