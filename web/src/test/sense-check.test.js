/**
 * A sense check asks and decides nothing
 * (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
 *
 * No Svelte render library here, so these read source. They hold the words
 * (never a poll or a vote), and the places a sense check must not be treated
 * as a vote: the banner, the detail page, the list, and the form.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('ProposalForm: raising a sense check', () => {
  const src = source('pages/ProposalForm.svelte');

  it('offers it as a type to everyone who sees the form, with its description', () => {
    expect(src).toMatch(/value: 'sense', label: 'Sense check', description: 'Ask what people think\. Nothing is decided\.'/);
    // Not behind canNominate, canStand or canProposeRemoval.
    const option = src.slice(src.indexOf("value: 'sense'") - 40, src.indexOf("value: 'sense'") + 40);
    expect(option).not.toMatch(/canNominate|canStand|canProposeRemoval/);
  });

  it('submits sense_check: true with only a title, a description, a window and the AI answer', () => {
    const payload = src.slice(src.indexOf('const sensePayload = {'), src.indexOf('const result = await api('));
    expect(payload).toMatch(/sense_check: true/);
    expect(payload).toMatch(/duration_hours: durationHours/);
    expect(payload).not.toMatch(/proposal_type|target_user_id|put_to_vote|removal|proposed_body/);
    expect(src).toMatch(/body: isSense \? sensePayload : payload/);
  });

  it('hides what a sense check does not carry, and labels the window', () => {
    // The ceremony chain is not a sense check's: it opens on `!isSense`.
    expect(src).toMatch(/\{#if !isSense\}[\s\S]{0,200}\{#if adminDecides && isPatchAdmin\}/);
    expect(src).toMatch(/\{#if !isSense\}\s*\{#if isElected && !canNominate && !canStand\}/);
    // The window is always asked for, and is labelled as asking.
    expect(src).toMatch(/\{#if isSense\}\s*\{@render durationField\('How long to ask'\)\}/);
    expect(src).toMatch(/advisoryVote \? 'How long to ask' : 'Voting Duration'/);
  });

  it('says Ask on the button', () => {
    expect(src).toMatch(/\{#if isSense\}\s*\{submitting \? 'Asking\.\.\.' : 'Ask'\}\s*\{:else\}/);
  });

  it('starts from a sense check the way it starts from a notice: by id, this patch only, an untouched form', () => {
    expect(src).toMatch(/getQuery\(\)\.get\('from_proposal'\)/);
    const lib = source('lib/proposalPrefill.js');
    expect(lib).toMatch(/api\(`proposals\/\$\{encodeURIComponent\(asked\)\}`\)/);
    expect(lib).toMatch(/data\.sense_check == null \|\| data\.node_id !== nodeId/);
    expect(src).toMatch(/senseCheckPrefill\(sourceId, patch\.value\.node\?\.id\)/);
    expect(src).toMatch(/if \(title\.trim\(\) \|\| body\.trim\(\)\) return;/);
    expect(src).toMatch(/Started from a sense check\. This is a new proposal\./);
    // Not shown once the type is Sense check: that is not a proposal.
    expect(src).toMatch(/\{#if startedFromSense && !isSense\}/);
    // It promises no vote: on an admin-decides or meets-elsewhere patch there is none.
    expect(src).not.toMatch(/voting opens when you submit/);
    // Nothing about the sense check goes to the API.
    const payload = src.slice(src.indexOf('const payload = {')).split('// A sense check carries')[0];
    expect(payload).not.toMatch(/sense|from_proposal|sourceId/i);
  });

  it('never reads a title or body from the query string', () => {
    expect(src).not.toMatch(/getQuery\(\)\.get\('(title|body)'\)/);
  });
});

describe('SenseCheck: the answering panel', () => {
  const src = source('components/SenseCheck.svelte');

  it('uses the three words and no others for the answers', () => {
    expect(src).toMatch(/label: 'Looks good'/);
    expect(src).toMatch(/label: 'Could be better'/);
    expect(src).toMatch(/label: 'Needs a rethink'/);
  });

  it('answers and takes back through the sense-answer route only', () => {
    expect(src).toMatch(/proposals\/\$\{proposalId\}\/sense-answer`, \{ method: 'PUT', body: \{ answer: value \} \}/);
    expect(src).toMatch(/proposals\/\$\{proposalId\}\/sense-answer`, \{ method: 'DELETE' \}/);
    expect(src).not.toMatch(/\/vote`/);
  });

  it('shows the buttons by the server\'s can_answer, and marks the viewer\'s own', () => {
    expect(src).toMatch(/\{#if sense\?\.can_answer\}/);
    expect(src).toMatch(/class:active=\{mine === a\.value\}/);
    expect(src).toMatch(/aria-pressed=\{mine === a\.value\}/);
  });

  it('offers taking an answer back only to somebody who has one', () => {
    expect(src).toMatch(/\{#if mine\}[\s\S]*Take back my answer/);
  });

  it('shows counts in neutral tones, how many answered, and what it is not', () => {
    expect(src).toMatch(/\{answered\} of \{members\} members answered/);
    expect(src).toMatch(/Nothing is decided by a sense check\./);
    // None of the three is a yes or a no: no green, no red, no approve or
    // reject in the markup or styles (comments may say what it is not).
    const shown = src.replace(/\/\/[^\n]*/g, '').replace(/<!--[\s\S]*?-->/g, '');
    expect(shown).not.toMatch(/color-success|color-error|approve|reject/);
  });

  it('never shows who answered', () => {
    expect(src).not.toMatch(/voters|Show voters|display_name|username|user_id/);
  });

  it('is never a poll or a vote in anything a person reads', () => {
    const copy = src.replace(/<script>[\s\S]*?<\/script>/, '').replace(/<style>[\s\S]*?<\/style>/, '').replace(/<!--[\s\S]*?-->/g, '');
    expect(copy).not.toMatch(/\b(poll|vote|voted|voting)\b/i);
  });
});

describe('ProposalStatusBanner: sounding and sounded', () => {
  const src = source('components/ProposalStatusBanner.svelte');

  it('says a sense check decides nothing, while it is open', () => {
    expect(src).toMatch(/\{:else if effectiveState === 'sounding'\}/);
    expect(src).toMatch(/'Nothing is decided by it\.'/);
    expect(src).toMatch(/Sense check\. \$\{senseLeft\}\. /);
  });

  it('says it closed and nothing was decided, from the state and not the status', () => {
    expect(src).toMatch(/\{:else if effectiveState === 'sounded'\}[\s\S]*This sense check has closed\. Nothing was decided\./);
  });

  it('reads sounding and sounded before the voting and withdrawn branches', () => {
    const sounding = src.indexOf("{:else if effectiveState === 'sounding'}");
    const sounded = src.indexOf("{:else if effectiveState === 'sounded'}");
    expect(sounding).toBeGreaterThan(-1);
    expect(sounded).toBeGreaterThan(-1);
    expect(sounding).toBeLessThan(src.indexOf("{:else if effectiveState === 'voting' && advisory}"));
    // A sense check that closed by the clock has status withdrawn: it must not
    // fall into the branch that says "Withdrawn by the author."
    expect(sounded).toBeLessThan(src.indexOf("{:else if effectiveState === 'withdrawn'}"));
  });

  it('the sounding branch never says voting is open', () => {
    const branch = src.slice(src.indexOf("{:else if effectiveState === 'sounding'}"), src.indexOf("{:else if effectiveState === 'sounded'}")).replace(/<!--[\s\S]*?-->/g, '');
    expect(branch).not.toMatch(/Voting is open|votingLine|advisoryLine/);
  });

  it('gives the author a withdraw action on an open one', () => {
    const branch = src.slice(src.indexOf("{:else if effectiveState === 'sounding'}"), src.indexOf("{:else if effectiveState === 'sounded'}"));
    expect(branch).toMatch(/\{#if mayWithdraw\}/);
    expect(branch).toMatch(/onConfirm=\{handleWithdraw\}/);
  });
});

describe('ProposalDetail: a sense check page', () => {
  const src = source('pages/ProposalDetail.svelte');

  it('knows a sense check by the server\'s object and by nothing else', () => {
    expect(src).toMatch(/let isSense = \$derived\(proposal\?\.sense_check != null\)/);
  });

  it('shows no vote section, no sticky bar and no election panel for one', () => {
    expect(src).toMatch(/\{#if !isSense && !isElection && !isDirectChange && showsTally\}/);
    expect(src).toMatch(/\{#if proposal && !isSense && !isElection && isVoting && canVote/);
    expect(src).toMatch(/\{#if isElection\}\s*<ElectionPanel/);
    const panel = src.slice(src.indexOf('{#if isSense}\n          <section'), src.indexOf('{#if !isSense && !isElection'));
    expect(panel).toMatch(/<SenseCheck proposalId=\{proposal\.id\} sense=\{proposal\.sense_check\}/);
    expect(panel).not.toMatch(/VoteSection|StickyVoteBar|ElectionPanel/);
  });

  it('says Asked by, and badges the type', () => {
    expect(src).toMatch(/\{:else if isSense\}\s*<span class="lt-muted">Asked by \{proposal\.author_name/);
    expect(src).toMatch(/\{:else if isSense\}\s*<span class="type-badge">Sense check<\/span>/);
  });

  it('offers Raise as a proposal on an open or a closed one, to anyone who may propose', () => {
    expect(src).toMatch(/canRaise = \$derived\(canNominate && isSense && \(effectiveState === 'sounding' \|\| effectiveState === 'sounded'\)\)/);
    expect(src).toMatch(/governance\/new\?from_proposal=\$\{encodeURIComponent\(proposal\.id\)\}/);
    expect(src).toMatch(/lt-btn-secondary"[\s\S]{0,300}Raise as a proposal<\/button>/);
    // Only an id travels.
    expect(src).not.toMatch(/from_proposal=[^`'"]*(proposal\.title|proposal\.body)/);
  });

  it('keeps outcome notes for a closed sense check', () => {
    expect(src).toMatch(/\(isSense && effectiveState === 'sounded'\)/);
  });
});

describe('Proposals list and glimpse: a sense check is not a vote', () => {
  const row = source('lib/proposalRow.js');
  const list = source('pages/ProposalList.svelte');
  const glimpse = source('components/PatchProfileGlimpses.svelte');

  it('words a row open, closed or withdrawn, from the state', () => {
    expect(row).toMatch(/export function senseRowWord\(p\)/);
    expect(row).toMatch(/p\.state === 'sounding'\) return 'open'/);
    expect(row).toMatch(/p\.state === 'sounded'\) return 'closed'/);
    expect(row).toMatch(/return 'withdrawn'/);
  });

  it('badges the row and labels it from the word, before any approved or applied logic', () => {
    expect(list).toMatch(/\{#if proposal\.sense_check\}\s*<span class="type-badge">Sense check<\/span>/);
    expect(list).toMatch(/if \(p\.sense_check\) return senseRowWord\(p\);\s*if \(isDirectRow\(p\)\)/);
    expect(list).toMatch(/status === 'closed'\) return 'status-withdrawn'/);
  });

  it('never shows approve and reject counts on a sense check row, because it has none', () => {
    // The server sends 0 and 0; the bar is behind a sum above zero.
    expect(list).toMatch(/\(proposal\.approve_count \|\| 0\) \+ \(proposal\.reject_count \|\| 0\) > 0/);
  });

  it('says its clock as closing, not as voting ended', () => {
    expect(list).toMatch(/proposal\.sense_check \? senseRemaining\(proposal\.voting_ends_at\) : timeRemaining\(proposal\.voting_ends_at\)/);
  });

  it('the profile glimpse words it the same way', () => {
    expect(glimpse).toMatch(/if \(p\.sense_check\) return senseRowWord\(p\);/);
  });

  it('never counts one as a vote owed: the dashboard and hub read the server\'s counts', () => {
    const dash = source('pages/Dashboard.svelte');
    expect(dash).toMatch(/data\.awaiting_your_vote \?\? 0/);
    const hub = source('components/GovernanceOverview.svelte');
    expect(hub).toMatch(/overview\.needs_vote > 0/);
    // It owes nothing on a sense check: the needs_vote line never mentions one.
    const needs = hub.slice(hub.indexOf('overview.needs_vote > 0'), hub.indexOf('overview.needs_vote > 0') + 600);
    expect(needs).not.toMatch(/sense/);
  });
});

describe('The hub counts proposals and sense checks apart, and they sum to the list', () => {
  const hub = source('components/GovernanceOverview.svelte');

  it('keeps the open proposals count and adds a separate, pluralised sense check item', () => {
    expect(hub).toMatch(/\{overview\.open_proposals\} open proposal\{overview\.open_proposals !== 1 \? 's' : ''\}/);
    expect(hub).toMatch(/\{#if overview\.open_sense_checks > 0\}/);
    expect(hub).toMatch(/\{overview\.open_sense_checks\} sense check\{overview\.open_sense_checks !== 1 \? 's' : ''\}/);
    // Both link to the same list.
    const block = hub.slice(hub.indexOf('{#if overview.open_sense_checks > 0}'), hub.indexOf('{#if overview.open_sense_checks > 0}') + 500);
    expect(block).toMatch(/governance\/proposals/);
  });
});

describe('A sense check page and the places that name one', () => {
  it('shows a closed one the viewer\'s own answer', () => {
    const src = source('components/SenseCheck.svelte');
    expect(src).toMatch(/\{#if !sense\?\.open && mineWords\}/);
    expect(src).toMatch(/You answered: \{mineWords\}\./);
  });

  it('tells the author before a revision clears answers', () => {
    const rev = source('components/ReviseProposal.svelte');
    expect(rev).toMatch(/\{#if clearsAnswers\}\{' '\}Answers already given are cleared\.\{\/if\}/);
    const detail = source('pages/ProposalDetail.svelte');
    expect(detail).toMatch(/clearsAnswers=\{isSense && \(proposal\.sense_check\?\.answered \|\| 0\) > 0\}/);
  });

  it('the form asks what is being asked, not what happens if it passes', () => {
    const form = source('pages/ProposalForm.svelte');
    expect(form).toMatch(/\{:else if isSense\}\s*<textarea[^>]*placeholder="What you are asking and why\. Use \*\*bold\*\*, \*italic\*, and - lists\."/);
  });

  it('the finder and the glimpse label a sense check from its state, never the raw status', () => {
    const finder = source('lib/finderProviders.js');
    expect(finder).toMatch(/p\.sense_check \? `Sense check, \$\{senseRowWord\(p\)\}` : p\.status/);
    const glimpse = source('components/PatchProfileGlimpses.svelte');
    expect(glimpse).toMatch(/\{proposal\.sense_check \? 'Sense check, ' : ''\}\{proposalWhen\(proposal\)\}/);
    expect(glimpse).toMatch(/if \(p\.sense_check\) return senseRowWord\(p\);/);
  });
});

describe('The activity feed words it as a sense check', () => {
  const src = source('pages/Activity.svelte');
  it('labels the type', () => {
    expect(src).toMatch(/sense_check: 'Sense check'/);
  });
});
