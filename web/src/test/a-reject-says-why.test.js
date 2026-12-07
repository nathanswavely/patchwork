/**
 * A reject on a consensus proposal says why.
 *
 * One reject defeats a proposal judged by consensus, so the voter who blocks
 * it owes the discussion a reason, posted as a comment and linked to the
 * ballot. The server decides when (from the proposal's frozen terms); the
 * page only asks.
 *
 * There is no Svelte render library in this project, so component wiring is
 * asserted against source text.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('VoteSection: a reject asks for a reason first', () => {
  const src = source('components/VoteSection.svelte');

  it('takes the server answers as props', () => {
    expect(src).toMatch(/rejectNeedsReason = false/);
    expect(src).toMatch(/myReasonCommentId = null/);
    expect(src).toMatch(/onShowReason = \(\) => \{\}/);
  });

  it('opens the form instead of posting when a reject has no live reason', () => {
    expect(src).toMatch(/value === 'reject' && rejectNeedsReason && !myReasonCommentId/);
    expect(src).toMatch(/openReasonForm\(\);\s*return;/);
  });

  it('shows the labelled textarea, the line about the discussion, and both buttons', () => {
    expect(src).toContain('Why you are rejecting');
    expect(src).toContain('On this proposal one reject defeats it. Your reason is posted in the discussion.');
    expect(src).toMatch(/lt-btn lt-btn-danger lt-btn-sm[^>]*>Reject</);
    expect(src).toMatch(/lt-btn lt-btn-secondary lt-btn-sm[\s\S]*?>Cancel</);
  });

  it('refuses an empty reason without posting', () => {
    expect(src).toMatch(/if \(!reason\.trim\(\)\) \{\s*reasonError = 'Write your reason\.';\s*return;/);
  });

  it('posts the value with the reason, and only a reject carries one', () => {
    expect(src).toMatch(/castVote\('reject', reason\.trim\(\)\)/);
    expect(src).toMatch(/if \(why\) body\.reason = why/);
  });

  it('leaves approve and abstain posting straight away', () => {
    expect(src).toMatch(/onclick=\{\(\) => chooseVote\('approve'\)\}/);
    expect(src).toMatch(/onclick=\{\(\) => chooseVote\('abstain'\)\}/);
    expect(src).toMatch(/askingReason = false;\s*castVote\(value\);/);
  });

  it('keeps the closing-ballot warning', () => {
    expect(src).toMatch(/\{#if closingWarning\}/);
    expect(src).toMatch(/closingBallots\.length === 0/);
  });

  it('links a reject to its reason in the voters list', () => {
    expect(src).toMatch(
      /voter\.value === 'reject' && voter\.reason_comment_id[\s\S]*?class="lt-btn-link" onclick=\{\(\) => onShowReason\(voter\.reason_comment_id\)\}>Reason</
    );
  });
});

describe('ProposalDetail: wires the reason through', () => {
  const src = source('pages/ProposalDetail.svelte');

  it('passes the server answers and sends "Reason" to the discussion tab', () => {
    expect(src).toMatch(/rejectNeedsReason=\{proposal\.reject_needs_reason === true\}/);
    expect(src).toMatch(/myReasonCommentId=\{proposal\.my_reason_comment_id \|\| null\}/);
    expect(src).toMatch(/onShowReason=\{\(id\) => \{ focusCommentId = id; activeTab = 'discussion'; \}\}/);
    expect(src).toMatch(/focusId=\{focusCommentId\}/);
  });

  it('hides the sticky bar where a reject must say why, as it does for a closing ballot', () => {
    expect(src).toMatch(/!\(proposal\.closing_ballots\?\.length > 0\) && !proposal\.reject_needs_reason\}/);
    expect(src).toMatch(/the bar posts a bare value/);
  });
});

describe('VoteSection: the form meets a stale reason and takes focus', () => {
  const src = source('components/VoteSection.svelte');

  it('focuses the textarea when the form opens', () => {
    expect(src).toMatch(/bind:this=\{reasonField\}/);
    expect(src).toMatch(/await tick\(\);\s*reasonField\?\.focus\(\)/);
  });

  it('opens the form when the server says a bare reject needs a reason', () => {
    expect(src).toMatch(/value === 'reject' && !why && \/needs a reason\/\.test\(e\.message/);
  });
});

describe('ProposalDetail: the discussion count comes from the server after a vote', () => {
  const src = source('pages/ProposalDetail.svelte');
  it('resets threadCount once the refetch lands', () => {
    expect(src).toMatch(/proposal = await api\(`proposals\/\$\{proposalId\}`\);[\s\S]{0,200}?threadCount = null;/);
  });
});

describe('terms: the rule is visible before acting', () => {
  const src = source('lib/governanceRules.js');
  it('adds a row to the vote terms when the frozen terms carry the stamp', () => {
    expect(src).toMatch(/if \(terms\.reject_needs_reason\) \{\s*rows\.push\(\{ label: 'A reject needs a reason'/);
  });
});

describe('CommentThread: marks the comment that is a reason', () => {
  const src = source('components/CommentThread.svelte');

  it('tags a comment and a reply with vote_reason', () => {
    expect(src).toMatch(/comment\.vote_reason\}<span class="comment-tag">Reason for rejecting</);
    expect(src).toMatch(/reply\.vote_reason\}<span class="comment-tag">Reason for rejecting</);
  });

  it('styles the tag like the timestamp beside it, with no new colour', () => {
    expect(src).toMatch(/\.comment-tag \{[^}]*color: var\(--color-text-muted\)/);
  });
});

describe('CommentThread: deleting a reason says the reject stays', () => {
  const src = source('components/CommentThread.svelte');

  it('words both cases', () => {
    expect(src).toContain('Your reject stays until you change your vote.');
    expect(src).toContain('Their reject stays.');
    expect(src).toMatch(/isMine\(c\) \? 'Your reject stays until you change your vote\.' : 'Their reject stays\.'/);
  });

  it('shows the note beside every armed delete of a reason', () => {
    const notes = src.match(/deletingId === \w+\.id && \w+\.vote_reason\}<span class="delete-note/g) || [];
    const deletes = src.match(/'Confirm delete\?'/g) || [];
    expect(notes.length).toBe(deletes.length);
  });

  it('gives every comment an id and scrolls to the focused one', () => {
    expect(src).toMatch(/id="comment-\{comment\.id\}"/);
    expect(src).toMatch(/id="comment-\{reply\.id\}"/);
    expect(src).toMatch(/id="comment-\{nestedReply\.id\}"/);
    expect(src).toMatch(/focusId = null/);
    expect(src).toMatch(/scrollIntoView/);
  });
});
