import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

// docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md,
// decision 1: a name set for one patch is presentation, never a second
// identity. Wherever a participant is named the name links to the profile,
// and where it is a name of this patch's the handle sits beside it.
//
// These read source text, as every frontend test here does, so they hold
// the wiring and not the rendering; the rendering was read in a running app.
const shipped = (rel) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8');

const personName = shipped('../components/PersonName.svelte');

describe('PersonName', () => {
  it('links the name to the profile and puts the handle beside a patch name', () => {
    expect(personName).toMatch(/href="\/users\/\{username\}"/);
    expect(personName).toMatch(/\{#if patchName\}\{' '\}<span class="lt-muted person-name-handle">@\{username\}<\/span>\{\/if\}/);
  });

  it('draws plain text when there is no account to point at', () => {
    // A deleted account's username is blank (usernameExpr).
    expect(personName).toMatch(/\{#if username\}[\s\S]*<a[\s\S]*\{:else\}\{shown\}\{\/if\}/);
  });

  it('draws no link inside a card that is already one, and keeps the handle', () => {
    // The proposal list's card is an anchor; a link within a link is invalid
    // and a click would go two places.
    expect(personName).toMatch(/\{#if plain\}\{shown\}\{:else\}<a/);
    const list = shipped('../pages/ProposalList.svelte');
    expect(list).toMatch(/<a\s+href="\/patches\/\{slug\}\/governance\/\{proposal\.id\}"\s+class="proposal-card lt-card"/);
    expect(list).toMatch(/patchName=\{proposal\.author_patch_name\} plain \/>/);
  });
});

describe('every place a participant is named', () => {
  const surfaces = [
    ['../components/CommentThread.svelte', /<PersonName name=\{(comment|reply|nestedReply)\.author_name\} username=\{\1\.author_username\} patchName=\{\1\.author_patch_name\}/g, 3],
    ['../pages/NoticeDetail.svelte', /<PersonName name=\{(notice|reply)\.author_display_name\} username=\{\1\.author_username\} patchName=\{\1\.author_patch_name\}/g, 2],
    ['../pages/PatchNoticeboard.svelte', /<PersonName name=\{n\.author_display_name\} username=\{n\.author_username\} patchName=\{n\.author_patch_name\}/g, 1],
    ['../pages/ProposalList.svelte', /<PersonName name=\{proposal\.author_name\} username=\{proposal\.author_username\} patchName=\{proposal\.author_patch_name\}/g, 1],
    ['../pages/ProposalDetail.svelte', /<PersonName name=\{proposal\.author_name\} username=\{proposal\.author_username\} patchName=\{proposal\.author_patch_name\}/g, 2],
    ['../pages/ProposalDetail.svelte', /<PersonName name=\{proposal\.target_user_name\} username=\{proposal\.target_user_username\} patchName=\{proposal\.target_user_patch_name\}/g, 4],
    ['../components/RevisionHistory.svelte', /<PersonName name=\{rev\.author_name\} username=\{rev\.author_username\} patchName=\{rev\.author_patch_name\}/g, 1],
    ['../components/VoteSection.svelte', /<PersonName name=\{voter\.display_name\} username=\{voter\.username\} patchName=\{voter\.patch_name\}/g, 1],
    ['../components/ElectionPanel.svelte', /<PersonName name=\{c\.display_name\} username=\{c\.username\} patchName=\{c\.patch_name\}/g, 1],
    ['../components/GovernanceOverview.svelte', /<PersonName name=\{seat\.display_name\} username=\{seat\.username\} patchName=\{seat\.patch_name\}/g, 1],
  ];
  for (const [file, pattern, times] of surfaces) {
    it(`${file} names them through PersonName`, () => {
      expect((shipped(file).match(pattern) || []).length).toBe(times);
    });
  }

  it('leaves no bare author name on a comment, a notice or a reply', () => {
    expect(shipped('../components/CommentThread.svelte')).not.toMatch(/<span class="comment-author">\{/);
    expect(shipped('../pages/NoticeDetail.svelte')).not.toMatch(/<span( class="comment-author")?>\{(notice|reply)\.author_display_name/);
    expect(shipped('../pages/PatchNoticeboard.svelte')).not.toMatch(/<span>\{n\.author_display_name/);
  });
});

describe("a holder's removal of their title sticks", () => {
  // The holder's side lives in the per-patch sheet (GitHub issue 567), which
  // My Patches and the patch's own standing menu both open.
  const mine = shipped('../components/YouInPatchSheet.svelte');
  const members = shipped('../pages/PatchSettingsMembers.svelte');

  it('lets the holder allow a title again where they removed it', () => {
    expect(mine).toMatch(/body: \{ allow_title: true \}/);
    expect(mine).toMatch(/\{:else if m\.title_declined\}[\s\S]*?<button class="lt-btn lt-btn-sm" type="button" onclick=\{allowTitle\}>Allow a title<\/button>/);
    // Removing marks the row at once, so the control appears without a reload.
    expect(mine).toMatch(/m\.title = '';[\s\S]*?m\.title_declined = true;/);
  });

  it('offers a patch admin no title control for a member who removed theirs', () => {
    expect(members).toMatch(/\{#if member\.title_declined\}\s*\n\s*<span class="lt-muted title-declined"[^>]*>Removed their title<\/span>\s*\n\s*\{:else\}\s*\n\s*<button/);
  });
});
