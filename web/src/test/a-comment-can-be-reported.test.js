/**
 * The web half of docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md:
 * Report on a proposal comment, the patch queue's comment row, the instance
 * queue's escalated row, and the bell's icons. Source text only.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function shipped(rel) {
  return readFileSync(resolve(__dirname, '..', rel), 'utf8')
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

describe('ReportButton knows a comment (decision 1)', () => {
  const src = shipped('components/ReportButton.svelte');
  it('names it and does not ask the AI question', () => {
    expect(src).toContain("comment: 'comment' }");
    expect(src).toContain("const AI_ASKED = new Set(['node', 'event', 'proposal', 'notice']);");
  });
  it('says the patch hears first', () => {
    expect(src).toContain("Reports go to this patch's admins first");
  });
});

describe('CommentThread draws Report beside Block at every level', () => {
  const src = shipped('components/CommentThread.svelte');
  it('imports it and puts it before Block at all three levels', () => {
    expect(src).toContain("import ReportButton from './ReportButton.svelte';");
    for (const v of ['comment', 'reply', 'nestedReply']) {
      // Report for anyone but the author; Block only where there is a
      // person to block, which a deleted account is not.
      expect(src).toMatch(new RegExp(`<ReportButton entityType="comment" entityId=\\{${v}\\.id\\} entityName="this comment" />\\s*\\{/if\\}\\s*\\{#if !isMine\\(${v}\\) && ${v}\\.author_username\\}\\s*<BlockButton userId=\\{${v}\\.author_id\\}`));
      expect(src).toMatch(new RegExp(`\\{#if !isMine\\(${v}\\)\\}\\s*<ReportButton`));
    }
  });
  it('is inside the branch a blocked row skips', () => {
    expect(src).toContain('{#if comment.hidden_by_block}');
    expect(src.indexOf('<ReportButton')).toBeGreaterThan(src.indexOf('{#if comment.hidden_by_block}'));
    // Three for readers, and two beside a hidden comment or reply for an admin
    // who blocked its author (the block ADR, decision 9).
    expect(src.match(/<ReportButton/g)).toHaveLength(5);
  });
});

describe("the patch's queue shows a comment row", () => {
  const src = shipped('pages/PatchSettingsNoticeboard.svelte');
  it('says it sits under a proposal and links there', () => {
    expect(src).toContain('under a proposal');
    expect(src).toContain('/patches/{slug}/governance/{r.proposal_id}');
    expect(src).toContain('comments under proposals');
  });
  it('offers no Close replies on a comment', () => {
    expect(src).toMatch(/\{#if r\.entity_type !== 'comment'\}\s*<option value="close_replies">/);
    expect(src).toContain('<option value="remove">Remove the {r.entity_type}</option>');
  });
});

describe("the instance queue shows a comment that waited", () => {
  const src = shipped('pages/AdminReports.svelte');
  it('says it went to the patch first', () => {
    expect(src).toContain("Sent to this patch's admins first. Nobody answered within 24 hours.");
    expect(src).toContain("{#if report.entity_type === 'comment'}");
  });
  it('keeps Warn and Suspend off it and sends remove_content', () => {
    expect(src).toMatch(/\{#if report\.entity_type !== 'comment'\}\s*<option value="warn">/);
    expect(src).toMatch(/\{#if report\.entity_type !== 'comment'\}\s*<option value="suspend_user">/);
    expect(src).toContain('<option value="remove_content">Remove content</option>');
  });
});

describe('the bell has an icon and a sender for the new types', () => {
  it('marks a reported comment as moderation, not conversation', () => {
    const src = shipped('components/NotifIcon.svelte');
    expect(src.indexOf("['comment.reported', ShieldWarning]")).toBeGreaterThan(-1);
    expect(src.indexOf("['comment.reported'")).toBeLessThan(src.indexOf("['comment.', ChatCircle]"));
    expect(src).toContain("['admin.', Wrench]");
  });
  it('labels the two admin types Admin and the patch one with its patch', async () => {
    const { describeNotification } = await import('../lib/notificationRow.js');
    for (const type of ['admin.report', 'admin.report_escalated']) {
      expect(describeNotification({ type, title: 't', node_name: 'Brayer Press' }).context).toBe('Admin');
    }
    expect(describeNotification({ type: 'comment.reported', title: 't', node_name: 'Brayer Press' }).context).toBe('Brayer Press');
  });
});

// Decision 7: a report about the viewing admin's own comment is not theirs
// to answer, and they are not shown who filed it.
describe("the patch's queue keeps a reported admin out of their own report", () => {
  const src = shipped('pages/PatchSettingsNoticeboard.svelte');

  it('withholds the reporter on that row', () => {
    expect(src).toContain('{#if !r.about_you}<span class="lt-muted">reported by {r.reporter_name}</span>{/if}');
  });

  it('offers no review, and says who answers instead', () => {
    expect(src).toContain("{#if tab === 'pending' && r.about_you}");
    expect(src).toContain('This is about your comment. Another admin answers it, or the instance admins if nobody does within a day.');
    const aboutYou = src.slice(src.indexOf("{#if tab === 'pending' && r.about_you}"), src.indexOf("{:else if tab === 'pending'}"));
    expect(aboutYou).not.toContain('startResolve');
  });
});

// Noticeboard reports go to the room (docs/adr/081), and the dialog says so.
describe('ReportButton tells a notice or reply report where it goes', () => {
  it("names the patch's admins, not the instance's", () => {
    const src = shipped('components/ReportButton.svelte');
    expect(src).toContain(`entityType === 'notice' || entityType === 'reply'`);
    expect(src).toContain(`"Reports go to this patch's admins."`);
  });
});
