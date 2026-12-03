/**
 * The web half of docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md:
 * the Block sheet, the placeholder line, where Block sits, and the Blocked
 * people page. Source text only, like every frontend test here.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Comments stripped, so a sentence quoted in one cannot pass for markup.
function shipped(rel) {
  return readFileSync(resolve(__dirname, '..', rel), 'utf8')
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

describe('the Block sheet says what a block does (decisions 2, 3, 5, 7)', () => {
  const src = shipped('components/BlockButton.svelte');

  it('is titled with the name and says it plainly', () => {
    expect(src).toContain('<h2 class="block-title">Block {name}?</h2>');
    expect(src).toContain("You won't see what {name} writes on noticeboards or under proposals, and it won't reach your notifications. {name} won't see your contact card. {name} isn't told.");
    expect(src).toContain('Proposals, votes and elections still show in full. If you share a patch, {name} is still in it: leaving the patch is how you stop sharing a room.');
  });

  it("offers a report, unchecked, through ReportButton's own dialog", () => {
    expect(src).toContain("let alsoReport = $state(false);");
    expect(src).toContain("Also report {name} to this quilt's stewards");
    expect(src).toContain('<ReportButton variant="headless" entityType="user"');
    expect(src).toContain('bind:open={reportOpen}');
  });

  it('puts the block with PUT and offers Block and Cancel', () => {
    expect(src).toContain("`users/me/blocked/${encodeURIComponent(userId)}`, { method: 'PUT' }");
    expect(src).toContain('lt-btn lt-btn-danger');
    expect(src).toContain('>Cancel</button>');
    expect(src).toContain('onBlocked()');
  });

  it('draws nothing signed out, for yourself, or with no id', () => {
    expect(src).toContain('{#if isLoggedIn() && userId && !isSelf}');
    expect(src).toContain('getUser()?.id === userId');
  });
});

describe('a hidden row is one line (decisions 2, 3)', () => {
  const src = shipped('components/HiddenByBlock.svelte');

  it('names the person and links to their profile', () => {
    expect(src).toContain('Hidden. You blocked');
    expect(src).toContain('/users/{username}');
  });

  it('has no way to show the item', () => {
    expect(src).not.toMatch(/\bShow\b/);
    expect(src).not.toContain('<button');
  });
});

describe('Block sits beside Report', () => {
  it('on a profile, with Unblock in its place once blocked', () => {
    const src = shipped('pages/UserProfile.svelte');
    expect(src).toContain('<ReportButton entityType="user"');
    expect(src).toContain('<BlockButton userId={profile.id}');
    expect(src).toContain('{#if profile.blocked_by_viewer}');
    expect(src).toContain('You blocked {profile.display_name || profile.username}.');
    expect(src).toContain('>Unblock</button>');
    expect(src).toContain("{ method: 'DELETE' }");
  });

  it('on a notice and on each reply', () => {
    const src = shipped('pages/NoticeDetail.svelte');
    expect(src).toContain('<ReportButton entityType="notice"');
    expect(src).toContain('<BlockButton userId={notice.author_id}');
    expect(src).toContain('<ReportButton entityType="reply"');
    expect(src).toContain('<BlockButton userId={reply.author_id}');
    expect(src).toContain('onBlocked={load}');
  });

  it('on each comment, reloading the thread', () => {
    const src = shipped('components/CommentThread.svelte');
    expect(src).toContain('<BlockButton userId={comment.author_id}');
    expect(src).toContain('<BlockButton userId={reply.author_id}');
    expect(src).toContain('<BlockButton userId={nestedReply.author_id}');
    expect(src).toContain('onBlocked={loadComments}');
  });
});

describe('a hidden row shows the placeholder and not the body', () => {
  it('in the notice page: the notice and each reply', () => {
    const src = shipped('pages/NoticeDetail.svelte');
    expect(src).toContain('{#if notice.hidden_by_block}');
    expect(src).toContain('{#if reply.hidden_by_block}');
    expect(src.match(/<HiddenByBlock /g).length).toBe(2);
    const hidden = src.slice(src.indexOf('{#if reply.hidden_by_block}'));
    expect(hidden.indexOf('<HiddenByBlock')).toBeLessThan(hidden.indexOf('<MarkdownRenderer content={reply.body}'));
  });

  it('in the thread: comment, reply and nested reply, with replies still drawn', () => {
    const src = shipped('components/CommentThread.svelte');
    expect(src).toContain('{#if comment.hidden_by_block}');
    expect(src).toContain('{#if reply.hidden_by_block}');
    expect(src).toContain('{#if nestedReply.hidden_by_block}');
    // The replies block is outside the comment's own {#if}/{:else}.
    const open = src.indexOf('{#if comment.hidden_by_block}');
    const replies = src.indexOf('{#if comment.replies && comment.replies.length > 0}');
    expect(replies).toBeGreaterThan(open);
    expect(src.slice(open, replies)).toContain('{/if}\n        {/if}');
  });

  it('on the board: one muted row, not a link', () => {
    const src = shipped('pages/PatchNoticeboard.svelte');
    const row = src.slice(src.indexOf('{#if n.hidden_by_block}'));
    expect(row.indexOf('<HiddenByBlock')).toBeLessThan(row.indexOf('<a href="/patches/{slug}/noticeboard/{n.id}"'));
    expect(row.indexOf('{:else}')).toBeLessThan(row.indexOf('<a href="/patches/{slug}/noticeboard/{n.id}"'));
  });
});

describe('Settings lists blocked people', () => {
  it('has a route, a nav entry and renders the page', () => {
    expect(shipped('App.svelte')).toContain("addRoute('/settings/blocked', 'settingsBlocked');");
    expect(shipped('App.svelte')).toContain("routeName === 'settingsBlocked'");
    expect(shipped('App.svelte')).toContain("const settingsRoutes = new Set(['settings', 'settingsNotifications', 'settingsSecurity', 'settingsBlocked'");
    expect(shipped('components/UserSettingsShell.svelte')).toContain("{ label: 'Blocked people', href: '/settings/blocked' }");
  });

  it('says what it does, lists with Unblock, and has an empty state', () => {
    const src = shipped('pages/BlockedSettings.svelte');
    expect(src).toContain('<h2>Blocked people</h2>');
    expect(src).toContain("Blocking hides what a person writes on noticeboards and under proposals, and keeps it out of your notifications. It doesn't hide proposals, votes or elections, and it doesn't hide public pages.");
    expect(src).toContain("You haven't blocked anyone.");
    expect(src).toContain('>Unblock</button>');
    expect(src).toContain('@{p.username}');
    expect(src).toContain('p.blocked_at');
  });

  it('walks the cursor to the end of the list', () => {
    expect(shipped('pages/BlockedSettings.svelte')).toContain('data.next_cursor');
  });
});
