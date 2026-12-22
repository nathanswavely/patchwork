// The patch profile head's stat row: followers, members, upcoming events,
// the number above its word (CONTEXT.md "Follower count", "Member count",
// "Upcoming events"). There is no render library here, so these hold the
// rules in the source text; what the row looks like is checked in a browser.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const head = source('components/PatchProfileStats.svelte');

describe('the stat row on the profile head', () => {
  it('is mounted by the head', () => {
    const src = source('components/PatchProfileHead.svelte');
    expect(src).toMatch(/<PatchProfileStats \{node\} \{loaded\} \{slug\} \{isUnclaimed\}/);
  });

  it('states followers on every patch, not only an unclaimed one', () => {
    // The head used to say "N Members" on an active patch and never its
    // followers, so a band's audience was invisible on its own page.
    expect(head).toMatch(/<li>\{@render stat\(node\.follower_count \|\| 0, 'follower', 'followers', ''\)\}<\/li>/);
  });

  it('leads with followers, then members, then upcoming events', () => {
    const followers = head.indexOf("'followers'");
    const members = head.indexOf("'members'");
    const upcoming = head.indexOf("'upcoming events'");
    expect(followers).toBeGreaterThan(-1);
    expect(followers).toBeLessThan(members);
    expect(members).toBeLessThan(upcoming);
  });

  it('gives an unclaimed patch no members figure', () => {
    expect(head).toMatch(/\{#if !isUnclaimed\}\s*<li>\{@render stat\(node\.member_count/);
  });

  it('never makes the followers figure a link', () => {
    // There is no public list of who follows a patch.
    expect(head).toMatch(/'follower', 'followers', ''\)/);
  });

  it('links members only where the roster shows this viewer somebody', () => {
    expect(head).toMatch(/'member', 'members', membersListOpen \?/);
    const rule = head.slice(head.indexOf('let membersListOpen'), head.indexOf('const countFormat'));
    expect(rule).toMatch(/!loaded/);
    expect(rule).toMatch(/member_count > 0/);
    expect(rule).toMatch(/followerPermissions\?\.members === false/);
    expect(rule).toMatch(/public_member_list \|\| 'nobody'\) !== 'nobody'/);
  });

  it('links upcoming events to the calendar', () => {
    expect(head).toMatch(/'upcoming event', 'upcoming events', `\/patches\/\$\{slug\}\/events`\)/);
  });

  it('holds the upcoming slot rather than borrowing the all-time count', () => {
    expect(head).toMatch(/class="stat-n stat-pending"/);
    const row = head.slice(head.indexOf('<ul class="profile-stats">'), head.indexOf('</ul>', head.indexOf('<ul class="profile-stats">')));
    expect(row).not.toMatch(/(?<!upcoming_)event_count/);
  });

  it('separates thousands rather than abbreviating', () => {
    expect(head).toMatch(/new Intl\.NumberFormat\(\)/);
    expect(head).not.toMatch(/notation:\s*'compact'/);
  });
});

describe('a follower count is called followers everywhere', () => {
  // "Following" is the standing control's word; as a count it read as being
  // about the viewer (CONTEXT.md "Follower count").
  const surfaces = [
    'components/PatchProfileHead.svelte',
    'components/PatchProfileStats.svelte',
    'components/QuiltCanvas.svelte',
    'pages/Discover.svelte',
    'pages/SocialHome.svelte',
    'components/SocialHomeCardsPanel.svelte',
    'pages/PatchMembers.svelte',
    'pages/PatchForOwner.svelte',
  ];
  for (const path of surfaces) {
    it(`${path} never labels a count "following"`, () => {
      const src = source(path);
      expect(src).not.toMatch(/[Ff]ollower_?[Cc]ount[^\n]*\} [Ff]ollowing\b/);
      expect(src).not.toMatch(/'1 following'/);
    });
  }

  it('the patch cards say "upcoming events", never "upcoming" alone', () => {
    const src = source('components/SocialHomeCardsPanel.svelte');
    expect(src).not.toMatch(/\{patch\.upcoming_event_count\} upcoming\{/);
    expect(src).toMatch(/\{patch\.upcoming_event_count\} upcoming event\{/);
  });
});
