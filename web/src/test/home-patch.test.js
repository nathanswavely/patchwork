import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { homePatchOffer, slugFromPatchAddress } from '../lib/homePatch.js';

// The home patch (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).

const read = (p) => readFileSync(fileURLToPath(new URL(p, import.meta.url)), 'utf8');
const open = { slug: 'our-quilt', name: 'Our Quilt', membership_policy: 'open' };
const approval = { ...open, membership_policy: 'approval_required' };

describe('whether this person is offered the home patch', () => {
  it('offers nothing when the quilt names none', () => {
    expect(homePatchOffer(null, {})).toBeNull();
    expect(homePatchOffer(undefined)).toBeNull();
    expect(homePatchOffer({}, {})).toBeNull();
  });

  it('says what will happen: a join on an open patch, a request where admins approve', () => {
    expect(homePatchOffer(open, {})).toMatchObject({ slug: 'our-quilt', name: 'Our Quilt', kind: 'join' });
    expect(homePatchOffer(approval, {})).toMatchObject({ kind: 'ask', policy: 'approval_required' });
  });

  it('offers nothing where nobody can join, or the policy is one it does not know', () => {
    expect(homePatchOffer({ ...open, membership_policy: 'invite_only' }, {})).toBeNull();
    expect(homePatchOffer({ ...open, membership_policy: 'lottery' }, {})).toBeNull();
  });

  it('offers nothing to someone already in, and still offers it to a follower', () => {
    expect(homePatchOffer(open, { role: 'member' })).toBeNull();
    expect(homePatchOffer(open, { role: 'admin' })).toBeNull();
    expect(homePatchOffer(open, { role: 'follower' })).not.toBeNull();
  });

  it('offers nothing to someone who has asked, been invited, or been banned', () => {
    expect(homePatchOffer(approval, { requested: true })).toBeNull();
    expect(homePatchOffer(open, { invited: true })).toBeNull();
    expect(homePatchOffer(open, { banned: true })).toBeNull();
  });

  it('honours the viewer who hides amended linings, and only for an amended one', () => {
    expect(homePatchOffer(open, { hidesAmended: true, liningStatus: 'diverged' })).toBeNull();
    expect(homePatchOffer(open, { hidesAmended: true, liningStatus: 'pristine' })).not.toBeNull();
    expect(homePatchOffer(open, { hidesAmended: true, liningStatus: 'stale' })).not.toBeNull();
    expect(homePatchOffer(open, { hidesAmended: false, liningStatus: 'diverged' })).not.toBeNull();
  });
});

describe('the address an admin types', () => {
  it('takes a slug or a link to the patch', () => {
    expect(slugFromPatchAddress(' our-quilt ')).toBe('our-quilt');
    expect(slugFromPatchAddress('https://quilt.example/patches/our-quilt')).toBe('our-quilt');
    expect(slugFromPatchAddress('https://quilt.example/patches/our-quilt/events?x=1')).toBe('our-quilt');
    expect(slugFromPatchAddress('')).toBe('');
  });
});

describe('the offer component', () => {
  const src = read('../components/HomePatchOffer.svelte');

  it('decides through the one rule, and waits for the patch to answer about the viewer', () => {
    expect(src).toMatch(/homePatchOffer\(home,/);
    expect(src).toMatch(/!user \|\| !node \|\| !isMembershipsLoaded\(\)/);
    expect(src).toMatch(/banned: !!node\.is_banned/);
    expect(src).toMatch(/hidesAmended: !!user\.hide_amended_linings/);
  });

  it('joins through the ordinary sheet and sends the listing choice with the join', () => {
    expect(src).toMatch(/<JoinSheet/);
    expect(src).toMatch(/visible: listed/);
    expect(src).toMatch(/nodes\/\$\{slug\}\/join/);
  });

  it('never joins anybody on its own', () => {
    // The only call to the join endpoint is inside the sheet's confirm.
    expect(src.match(/\/join`/g)).toHaveLength(1);
    expect(src).toMatch(/onConfirm=\{handleJoin\}/);
    expect(src).not.toMatch(/\$effect\([^)]*\{[^}]*\/join/s);
  });

  it('calls it the place to talk about the quilt, and never the place that runs it', () => {
    const words = src.slice(src.indexOf('{#if offer}'), src.indexOf('<style>'));
    expect(words).toMatch(/a patch for talking about this quilt itself/);
    expect(words).not.toMatch(/\b(runs?|governs?|governance|decides?|in charge|official)\b/i);
  });

  it('never says "join" and never repeats the name of the quilt', () => {
    // A newcomer created an account a screen ago, and the home patch is
    // likely named after its quilt (decision 9). The membership keeps the
    // join sheet's own words, "Become a member".
    // `kind === 'join'` is the rule's own value, not a word anyone reads.
    const words = src.slice(src.indexOf('{#if offer}'), src.indexOf('<JoinSheet')).replaceAll("offer.kind === 'join'", '');
    expect(words).not.toMatch(/\bjoin\b/i);
    expect(words).not.toMatch(/instanceName/);
    expect(words).toMatch(/'Become a member\.'/);
    expect(words).toMatch(/'Ask to become a member\.'/);
  });

  it('names no quilt and no patch', () => {
    expect(src).not.toMatch(/Lancaster/i);
    expect(read('../lib/homePatch.js')).not.toMatch(/Lancaster/i);
  });
});

describe('where the offer appears', () => {
  it('is not on Welcome, which says what the account already follows', () => {
    // A new account follows the home patch from signup, so Welcome asks for
    // nothing: it tells the person the patch is on their quilt, and only
    // when their own memberships say the follow is there.
    const src = read('../pages/Welcome.svelte');
    expect(src).not.toMatch(/HomePatchOffer/);
    expect(src).toMatch(/getMembershipRoles\(\)\.get\(home\.slug\) === 'follower'/);
    expect(src).toMatch(/\{#if followsHome\}/);
    const line = src.slice(src.indexOf('{#if followsHome}'), src.indexOf('What is Patchwork?'));
    expect(line).toMatch(/Unfollow it any time/);
    expect(line).not.toMatch(/\bjoin\b/i);
    expect(line).not.toMatch(/instanceName/);
    expect(line).not.toMatch(/\b(runs?|governs?|decides?|official)\b/i);
  });

  it('is a third way out of an empty My Quilt, once', () => {
    const src = read('../components/QuiltCanvas.svelte');
    const at = src.indexOf('Browse the whole quilt</button>');
    expect(at).toBeGreaterThan(-1);
    expect(src.slice(at, at + 600)).toMatch(/<HomePatchOffer \/>/);
    expect(src.match(/<HomePatchOffer/g)).toHaveLength(1);
    // Not in the list beside it too: on a wide screen the two empty states
    // sit side by side and the offer was drawn twice.
    expect(read('../pages/SocialHome.svelte')).not.toMatch(/HomePatchOffer/);
  });

  it('is nowhere else', () => {
    // Two offers, no tour (decision 5). The intro card in particular stays
    // about the account.
    expect(read('../components/IntroCard.svelte')).not.toMatch(/HomePatch/);
  });
});

describe('Quilt settings', () => {
  const src = read('../pages/AdminQuiltSettings.svelte');
  it('sets and clears the home patch through the settings endpoint', () => {
    expect(src).toMatch(/body: \{ home_patch: slugFromPatchAddress\(address\) \}/);
    expect(src).toMatch(/saveHomePatch\(''\)/);
  });
  it('says why a named patch is not being offered', () => {
    expect(src).toMatch(/HOME_PATCH_REASONS\[homePatch\.reason\]/);
  });
  it('says joining it gives nobody a say over the quilt', () => {
    expect(src).toMatch(/gives\s+nobody a say over this quilt's settings or its admins/);
    expect(src).toMatch(/every new account starts out following/);
  });
});
