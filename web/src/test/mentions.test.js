import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { splitMentions, mentionAtCaret, mentionLabel, markUnnamed, linkMentionsInHtml } from '../lib/mentions.js';

// Mentions (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
// The server decides who is mentioned and says so in a `mentions` array; the
// page only finds those places in the text.

const src = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const ana = { user_id: 'u1', username: 'ana', display_name: 'Ana Ruiz' };

describe('splitMentions', () => {
  it('links only a handle the server listed', () => {
    const parts = splitMentions('hi @ana and @bob', [ana]);
    expect(parts).toEqual([{ text: 'hi ' }, { mention: ana }, { text: ' and @bob' }]);
  });

  it('leaves text alone when the server listed nobody', () => {
    expect(splitMentions('hi @ana', [])).toEqual([{ text: 'hi @ana' }]);
  });

  it('does not link inside an email address, a longer word or a path', () => {
    const text = 'mail x@ana.example, see @anabel and /@ana';
    expect(splitMentions(text, [ana])).toEqual([{ text }]);
  });

  it('links every occurrence, and one ending a sentence', () => {
    const parts = splitMentions('@ana, thanks @ana.', [ana]);
    expect(parts.filter((p) => p.mention)).toHaveLength(2);
    expect(parts[parts.length - 1]).toEqual({ text: '.' });
  });

  it('reads as the name the API gave', () => {
    expect(mentionLabel(ana)).toBe('@Ana Ruiz');
    expect(mentionLabel({ username: 'ana', display_name: '' })).toBe('@ana');
  });
});

// A mention the reader is given no person for is still drawn as a mention.
// The server says where those are (`unnamed_mentions`, in code points); the
// page never looks for the words, because anyone may type them.
describe('markUnnamed', () => {
  const mark = (n) => '\uE000' + n + '\uE001';

  it('marks the place the server named and no other with the same words', () => {
    const text = 'caf\u00e9 \u{1F389} @Hidden member, not @Hidden member';
    const got = markUnnamed(text, [{ start: 7, end: 21 }]);
    expect(got.labels).toEqual(['@Hidden member']);
    expect(got.text).toBe('caf\u00e9 \u{1F389} ' + mark(0) + ', not @Hidden member');
  });

  it('leaves a body alone when the server named no place', () => {
    expect(markUnnamed('typed @Hidden member', [])).toEqual({ text: 'typed @Hidden member', labels: [] });
    expect(markUnnamed('typed @Hidden member', undefined).labels).toEqual([]);
  });

  it('takes out a marker somebody put in the body themselves', () => {
    const got = markUnnamed(mark(7) + ' and @Someone', [{ start: 8, end: 16 }]);
    expect(got.text).toBe('7 and ' + mark(0));
    expect(got.labels).toEqual(['@Someone']);
  });

  it('ignores a place that is not inside the body', () => {
    const got = markUnnamed('short', [{ start: 2, end: 99 }, { start: -1, end: 2 }, { start: 'a', end: 3 }]);
    expect(got).toEqual({ text: 'short', labels: [] });
  });

  it('becomes a chip with no link, beside a named one that has its link', () => {
    const marks = markUnnamed('to @Hidden member and @ana', [{ start: 3, end: 17 }]);
    const html = linkMentionsInHtml('<p>' + marks.text + '</p>', [ana], marks.labels);
    expect(html).toBe(
      '<p>to <span class="mention mention-unnamed">@Hidden member</span> and ' +
        '<a class="mention" href="/users/ana">@Ana Ruiz</a></p>',
    );
  });

  it('is only its words inside code, a link or an attribute', () => {
    const marks = markUnnamed('@Someone', [{ start: 0, end: 8 }]);
    const html = linkMentionsInHtml(
      `<p><code>${marks.text}</code> <a href="/x" title="${marks.text}">${marks.text}</a></p>`,
      [],
      marks.labels,
    );
    expect(html).toBe('<p><code>@Someone</code> <a href="/x" title="@Someone">@Someone</a></p>');
  });

  it('draws no chip for the same words typed by hand', () => {
    const marks = markUnnamed('typed @Hidden member', []);
    expect(linkMentionsInHtml('<p>' + marks.text + '</p>', [ana], marks.labels)).toBe('<p>typed @Hidden member</p>');
  });
});

describe('mentionAtCaret', () => {
  it('finds the handle being typed', () => {
    expect(mentionAtCaret('can @an', 7)).toEqual({ start: 4, query: 'an' });
    expect(mentionAtCaret('@', 1)).toEqual({ start: 0, query: '' });
  });

  it('finds nothing once the handle is finished or was never one', () => {
    expect(mentionAtCaret('can @ana bring', 14)).toBeNull();
    expect(mentionAtCaret('mail x@an', 9)).toBeNull();
  });
});

describe('where mentions are wired', () => {
  it('asks the members list for names, and nothing else', () => {
    const field = src('../components/MentionField.svelte');
    expect(field).toMatch(/nodes\/\$\{slug\}\/members\?search=/);
    expect(field.match(/api\(/g)).toHaveLength(1);
  });

  it('hands the renderer the mentions beside every body', () => {
    expect(src('../pages/NoticeDetail.svelte')).toContain('mentions={notice.mentions}');
    expect(src('../pages/NoticeDetail.svelte')).toContain('mentions={reply.mentions}');
    const thread = src('../components/CommentThread.svelte');
    expect(thread).toContain('mentions={comment.mentions}');
    expect(thread).toContain('mentions={nestedReply.mentions}');
    expect(thread).not.toContain('<textarea');
  });

  it('hands the renderer the unnamed places beside every body too', () => {
    const notice = src('../pages/NoticeDetail.svelte');
    expect(notice).toContain('unnamed={notice.unnamed_mentions}');
    expect(notice).toContain('unnamed={reply.unnamed_mentions}');
    const thread = src('../components/CommentThread.svelte');
    expect(thread).toContain('unnamed={comment.unnamed_mentions}');
    expect(thread).toContain('unnamed={reply.unnamed_mentions}');
    expect(thread).toContain('unnamed={nestedReply.unnamed_mentions}');
  });

  it('tells a commenter on a published thread that it is public, and only there', () => {
    const thread = src('../components/CommentThread.svelte');
    expect(thread).toContain('publicThread = false');
    expect(thread).toMatch(/\{#if publicThread\}\s*<p class="public-note/);
    // Both composers that post something new carry it.
    expect(thread.match(/\{@render publicNote\(\)\}/g)).toHaveLength(2);
    // True only on a public record, and never for a removal.
    expect(src('../pages/ProposalDetail.svelte')).toContain(
      "publicThread={patch.value.node?.public_governance_record === 'everyone' && !proposal.removal}",
    );
    // The noticeboard is members only and says nothing of the kind.
    expect(src('../pages/NoticeDetail.svelte')).not.toContain('public-note');
  });

  it('draws an unnamed mention as a chip with no link, found by its place', () => {
    const lib = src('../lib/mentions.js');
    expect(lib).toContain("chip.className = 'mention mention-unnamed'");
    expect(lib).toContain("document.createElement('span')");
    expect(src('../components/MarkdownRenderer.svelte')).toContain('markUnnamed(content, unnamed)');
  });

  it('opens the list of names at the line being typed', () => {
    const field = src('../components/MentionField.svelte');
    expect(field).toContain('caretPlace(el, at.start)');
    expect(field).toContain('onscroll={place}');
    expect(field).toContain('new ResizeObserver(place)');
  });

  it('builds a mention link through the DOM, never from a string', () => {
    const lib = src('../lib/mentions.js');
    expect(lib).toContain('a.textContent = mentionLabel(part.mention)');
    expect(lib).toContain("closest('a, code, pre')");
  });
});

describe("a person's own level for one patch (issue #557)", () => {
  it('is offered on the patch menu to anyone with a relationship there', () => {
    const menu = src('../components/PatchOverflow.svelte');
    expect(menu).toContain('getMembershipRoles().has(slug)');
    expect(menu).toContain('<PatchNotificationLevel');
  });

  it('is listed in notification settings', () => {
    expect(src('../pages/NotificationPreferences.svelte')).toContain('users/me/patch-notification-levels');
  });
});
