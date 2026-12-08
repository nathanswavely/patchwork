import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { splitMentions, mentionAtCaret, mentionLabel } from '../lib/mentions.js';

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
