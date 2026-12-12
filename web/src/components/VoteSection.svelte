<script>
  import { tick } from 'svelte';
  import PersonName from './PersonName.svelte';
  import { api } from '../lib/api.js';
  import { timeLeft as timeLeftFor, timeLeftPhrase } from '../lib/datetime.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { readableVoteTerms } from '../lib/governanceRules.js';

  let {
    proposalId = '',
    approveCount = 0,
    rejectCount = 0,
    abstainCount = 0,
    // The electorate — the number the server's quorum math divides by
    // (docs/adr/044). Not the member count: those differ wherever a patch has
    // a tenure requirement, and showing the wrong one is how a quorum bar
    // disagrees with the outcome it is supposed to predict.
    electorateSize = 0,
    // This vote's terms, fixed when it opened (docs/adr/047). Quorum and
    // threshold were props before, and the payload never carried them — so
    // they arrived as 0 and 'majority' for every patch, and a consensus patch
    // with a 50% quorum was told it needed no quorum and carried by majority.
    terms = null,
    openedAt = null,
    userVote = null,
    votingEndsAt = null,
    // Off where a status banner above already says how long is left, so
    // the time is stated once rather than twice on the same screen.
    showTimeLeft = true,
    state: propState = 'voting',
    voters = [],
    // Whether this viewer is sent names with the ballots: 'shown', or
    // 'after_close' / 'withdrawn' / 'room_only' / 'never' on a removal
    // (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
    voterNames = 'shown',
    canVote = false,
    // Whether this tally is advice to a maintainer rather than the decision
    // (docs/adr/092), and what kind of proposal it is, which decides which
    // of the terms' two thresholds applies.
    advisory = false,
    proposalType = '',
    // The tenure actually in force and, for a member still inside it, the
    // day it lifts — both the server's answers (docs/adr/098). Never
    // `terms.min_voting_tenure_days`: the frozen terms carry the number the
    // patch configured, and a patch younger than that number is not running
    // it, so the page was reciting a rule while the button took the vote.
    tenureDays = 0,
    voteEligibleAt = '',
    // On a closed proposal this viewer cast no ballot on: whether they were
    // somebody who could have (the server's answer, F-070).
    couldHaveVoted = false,
    // Whether this vote closes once everyone has voted without a split, and
    // which of this viewer's ballots would be the one that closes it — both
    // the server's answers, from the rule the close runs
    // (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
    closesOnTurnout = false,
    closingBallots = [],
    // On a consensus proposal one reject defeats it, so a reject says why
    // (docs/adr/2026-12-06-a-reject-under-consensus-says-why.md). Both are the server's
    // answers: the first from the frozen terms, the second the viewer's own
    // live reason, which a re-cast does not need replaced.
    rejectNeedsReason = false,
    myReasonCommentId = null,
    // Opens the discussion where the reason was posted.
    onShowReason = () => {},
    onVote = () => {},
  } = $props();

  let quorumPercent = $derived(terms?.quorum_percent || 0);
  // The amendment threshold applies to amendments and to nothing else —
  // resolveProposal reads it only for proposal_type 'amendment'. This used
  // to prefer it for every proposal, so an action proposal on a
  // Collaborative patch said "Supermajority" while the server carried it
  // by majority.
  let threshold = $derived(
    proposalType === 'amendment' && terms?.amendment_threshold
      ? terms.amendment_threshold
      : terms?.decision_method || 'majority'
  );

  let voting = $state(false);
  let showVoters = $state(false);

  // The list is the whole record; the counts are only the ballots that still
  // count (docs/adr/044), so the two legitimately disagree and the list says
  // which rows are which. `counted === false` rather than `!counted`: a
  // payload without the field predates it, and those rows were all counted.
  let uncountedVotes = $derived(voters.filter((v) => v.counted === false).length);

  let totalVotes = $derived(approveCount + rejectCount + abstainCount);
  let approvePercent = $derived(totalVotes > 0 ? Math.round((approveCount / totalVotes) * 100) : 0);
  let rejectPercent = $derived(totalVotes > 0 ? Math.round((rejectCount / totalVotes) * 100) : 0);

  let quorumMet = $derived.by(() => {
    if (quorumPercent === 0) return true;
    if (electorateSize === 0) return false;
    return (totalVotes / electorateSize) * 100 >= quorumPercent;
  });

  let quorumNeeded = $derived(Math.ceil(electorateSize * quorumPercent / 100));

  // Whether more votes can still arrive. "Not yet met" is a promise about
  // the future, and on a proposal that has lapsed there is no future to
  // promise: late enthusiasm reopens nothing (docs/adr/097). Either the
  // proposal has settled, or the clock has run out on a vote the page is
  // still rendering ahead of the sweep.
  let windowClosed = $derived.by(() => {
    if (propState !== 'voting' && propState !== 'open') return true;
    const left = timeLeftFor(votingEndsAt);
    return !!(left && left.ended);
  });

  let timeLeft = $derived.by(() => {
    const left = timeLeftFor(votingEndsAt);
    if (!left) return '';
    if (left.ended) return 'Voting has ended';
    return `${timeLeftPhrase(left)} remaining`;
  });

  let thresholdExplain = $derived.by(() => {
    const explanations = {
      majority: 'Majority: more than half of votes must approve',
      supermajority: 'Supermajority: at least 2 out of 3 votes must approve',
      // Not "no reject votes allowed", which is a house rule printed
      // directly above a button labelled Reject: "if one reject kills it,
      // why is Reject a button I can press?" One reject is exactly how a
      // member blocks a consensus proposal, and the sentence now says the
      // button's job rather than forbidding it (F-129).
      consensus: 'Consensus: one reject blocks it',
      admin: 'Advisory: the maintainer decides, with this tally in front of them',
    };
    if (advisory) return explanations.admin;
    return explanations[threshold] || threshold;
  });

  // The day the tenure bar lifts for this viewer, in words. A date answers
  // the question a waiting member is actually asking; the rule in the
  // abstract does not.
  let eligibleDate = $derived(
    voteEligibleAt
      ? new Date(`${voteEligibleAt}T00:00:00`).toLocaleDateString(undefined, {
          month: 'long',
          day: 'numeric',
        })
      : ''
  );

  let termsLine = $derived.by(() => {
    if (!terms) return '';
    const when = openedAt
      ? new Date(openedAt).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
      : '';
    // Named as this vote's terms, not "Rules": they are the set frozen when
    // voting opened (docs/adr/047), and the patch's current rules, a link
    // away on the Governance page, may already say something else (F-080).
    const head = when ? `This vote's terms, fixed ${when}` : 'This vote\'s terms, fixed when voting opened';
    // Only the tenure in force, and only when it is holding somebody back.
    // A member who may already vote does not need the rule recited at them,
    // and a patch too young to run the rule must not print it at all.
    if (eligibleDate) {
      return `${head}. You can vote here from ${eligibleDate}`;
    }
    if (tenureDays > 0 && !canVote) {
      return `${head}. Voting requires ${tenureDays} days' membership`;
    }
    return head;
  });

  // The frozen terms as readable rows, in the rules page's own words.
  let termRows = $derived(readableVoteTerms(terms, tenureDays));

  // The warning before the ballot that closes the vote. After it there is
  // nothing left to change, so this is said before the click or not at all.
  const BALLOT_VERBS = { approve: 'approve', reject: 'reject', abstain: 'abstain' };
  let closingWarning = $derived.by(() => {
    if (!canVote || windowClosed || advisory || closingBallots.length === 0) return '';
    const lead = electorateSize === 1 ? "You're the only eligible voter." : 'Everyone else has voted.';
    if (closingBallots.length === 3) return `${lead} Your vote closes this vote, and it can't be changed after.`;
    const verbs = closingBallots.map((b) => BALLOT_VERBS[b]).filter(Boolean).join(' or ');
    return `${lead} If you ${verbs}, the vote closes and can't be changed after.`;
  });
  // The rule itself, for everyone else, while there is more than one voter.
  // Not beside the warning, which already says it for the one it applies to.
  let earlyCloseRule = $derived(
    closesOnTurnout && !advisory && !windowClosed && electorateSize > 1 && !closingWarning
      ? 'Closes early once everyone eligible has voted, unless some approved and some rejected.'
      : ''
  );

  const MY_VOTE_WORDS = { approve: 'You approved.', reject: 'You rejected.', abstain: 'You abstained.' };
  let myVoteWord = $derived(MY_VOTE_WORDS[userVote] || '');

  // A reject with no live reason asks for one first; everything else posts.
  let askingReason = $state(false);
  let reasonField = $state(null);
  let reason = $state('');
  let reasonError = $state('');

  function chooseVote(value) {
    if (value === 'reject' && rejectNeedsReason && !myReasonCommentId) {
      openReasonForm();
      return;
    }
    askingReason = false;
    castVote(value);
  }

  async function openReasonForm() {
    askingReason = true;
    await tick();
    reasonField?.focus();
  }

  async function submitReason(e) {
    e.preventDefault();
    if (!reason.trim()) {
      reasonError = 'Write your reason.';
      return;
    }
    reasonError = '';
    if (await castVote('reject', reason.trim())) {
      askingReason = false;
      reason = '';
    }
  }

  async function castVote(value, why) {
    voting = true;
    try {
      const body = { value };
      if (why) body.reason = why;
      await api(`proposals/${proposalId}/vote`, { method: 'POST', body });
      onVote(value);
      return true;
    } catch (e) {
      // The reason this reject leaned on was deleted since the page loaded:
      // ask for a new one rather than only saying no.
      if (value === 'reject' && !why && /needs a reason/.test(e.message || '')) {
        openReasonForm();
        return false;
      }
      showToast(e.message || 'Failed to vote', 'error');
      return false;
    } finally {
      voting = false;
    }
  }
  // A vote's word carries its tone; the text stays body color (AA).
  const VOTE_TONES = { approve: 'lt-tone-success', reject: 'lt-tone-error', abstain: 'lt-tone-muted' };
</script>

<div class="vote-section">
  <!-- Progress bar -->
  <div class="vote-bar">
    <div class="bar-fill approve-fill" style="width: {approvePercent}%"></div>
    <div class="bar-fill reject-fill" style="width: {rejectPercent}%"></div>
    {#if quorumPercent > 0}
      <div class="quorum-marker" style="left: {quorumPercent}%" title="Quorum: {quorumPercent}%"></div>
    {/if}
  </div>

  <!-- Counts -->
  <div class="vote-counts">
    <span class="approve-count">{approveCount} approve</span>
    <span class="sep">&middot;</span>
    <span class="reject-count">{rejectCount} reject</span>
    <span class="sep">&middot;</span>
    <span class="abstain-count">{abstainCount} abstain</span>
  </div>


  <!-- How this viewer voted, once the vote has closed (F-070). The buttons
       say it while voting is open; after that the box was three counts and
       a person's own ballot was only in the voter list. "You did not vote"
       is said only where the server says this person could have. -->
  {#if windowClosed && (myVoteWord || couldHaveVoted)}
    <p class="my-vote">{myVoteWord || 'You did not vote.'}</p>
  {/if}

  <!-- Quorum status -->
  <div class="quorum-status">
    {#if advisory}
      <span class="quorum-none lt-muted">No quorum. This vote advises; it does not decide.</span>
    {:else if quorumPercent > 0}
      {#if quorumMet}
        <span class="quorum-met">Quorum met ({totalVotes} of {electorateSize} voted, {quorumPercent}% needed)</span>
      {:else}
        <span class="quorum-unmet">{windowClosed ? 'Quorum not met' : 'Quorum not yet met'} ({totalVotes} of {quorumNeeded} needed)</span>
      {/if}
    {:else}
      <span class="quorum-none lt-muted">No quorum required</span>
    {/if}
  </div>

  <!-- Time remaining -->
  {#if showTimeLeft && timeLeft && (propState === 'voting' || propState === 'open')}
    <div class="time-remaining lt-muted">{timeLeft}</div>
  {/if}

  {#if closingWarning}
    <p class="closing-warning">{closingWarning}</p>
  {/if}

  <!-- Vote buttons -->
  {#if canVote && (propState === 'voting' || propState === 'open')}
    <div class="vote-buttons">
      <button
        class="vote-btn approve"
        class:active={userVote === 'approve'}
        onclick={() => chooseVote('approve')}
        disabled={voting}
      >
        {#if voting}<span class="lt-spinner"></span>{:else}{userVote === 'approve' ? 'Approved' : 'Approve'}{/if}
      </button>
      <button
        class="vote-btn reject"
        class:active={userVote === 'reject'}
        onclick={() => chooseVote('reject')}
        disabled={voting}
      >
        {#if voting}<span class="lt-spinner"></span>{:else}{userVote === 'reject' ? 'Rejected' : 'Reject'}{/if}
      </button>
      <button
        class="vote-btn abstain"
        class:active={userVote === 'abstain'}
        onclick={() => chooseVote('abstain')}
        disabled={voting}
      >
        {#if voting}<span class="lt-spinner"></span>{:else}{userVote === 'abstain' ? 'Abstained' : 'Abstain'}{/if}
      </button>
    </div>
    {#if askingReason}
      <form class="reason-form" onsubmit={submitReason}>
        <label for="reject-reason">Why you are rejecting</label>
        <textarea id="reject-reason" class="lt-field" rows="3" bind:this={reasonField} maxlength="2000" bind:value={reason} disabled={voting}></textarea>
        <p class="lt-muted">On this proposal one reject defeats it. Your reason is posted in the discussion.</p>
        {#if reasonError}<p class="lt-error-text">{reasonError}</p>{/if}
        <div class="reason-actions">
          <button type="submit" class="lt-btn lt-btn-danger lt-btn-sm" disabled={voting}>Reject</button>
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { askingReason = false; reasonError = ''; }}>Cancel</button>
        </div>
      </form>
    {/if}
  {/if}

  <!-- Threshold explanation -->
  <div class="threshold-info lt-muted">{thresholdExplain}</div>
  {#if earlyCloseRule}
    <div class="threshold-info lt-muted">{earlyCloseRule}</div>
  {/if}

  <!-- The terms this vote is judged by, fixed when it opened (docs/adr/047).
       Said always, not only when they diverge from the patch's current rules —
       and it is the only place a tenure requirement appears, so it is also the
       answer for someone who can see the vote and has no buttons. -->
  {#if termsLine}
    {#if termRows.length > 0}
      <details class="terms-info lt-muted">
        <summary>{termsLine}</summary>
        <dl class="terms-list">
          {#each termRows as row}
            <div class="terms-row">
              <dt>{row.label}</dt>
              <dd>{row.value}</dd>
            </div>
          {/each}
        </dl>
        <p class="terms-note">These were fixed when voting opened. The patch's current rules may differ.</p>
      </details>
    {:else}
      <div class="terms-info lt-muted">{termsLine}</div>
    {/if}
  {/if}

  <!-- Voter list -->
  {#if voterNames === 'after_close'}
    <p class="voter-names-note lt-muted">Names are shown when voting closes.</p>
  {:else if voterNames === 'withdrawn'}
    <p class="voter-names-note lt-muted">This vote was withdrawn, so names are not shown.</p>
  {:else if voterNames === 'room_only'}
    <p class="voter-names-note lt-muted">Names on this vote are shown to the patch's members.</p>
  {:else if voterNames === 'never'}
    <p class="voter-names-note lt-muted">You won't see names on a vote about you.</p>
  {:else if voters.length > 0}
    <button class="toggle-voters" onclick={() => showVoters = !showVoters}>
      {showVoters ? 'Hide' : 'Show'} voters ({voters.length})
    </button>
    {#if showVoters}
      <ul class="voter-list">
        {#each voters as voter}
          <li class:uncounted={voter.counted === false}>
            <span class="voter-name"><PersonName name={voter.display_name} username={voter.username} patchName={voter.patch_name} /></span>
            {#if voter.counted === false}
              <span class="voter-note lt-muted">not counted</span>
            {/if}
            {#if voter.value === 'reject' && voter.reason_comment_id}
              <button class="lt-btn-link" onclick={() => onShowReason(voter.reason_comment_id)}>Reason</button>
            {/if}
            <span class="voter-value lt-pill {VOTE_TONES[voter.value] || ''}">{voter.value}</span>
          </li>
        {/each}
      </ul>
      {#if uncountedVotes > 0}
        <p class="voter-list-note lt-muted">
          Not counted: cast by someone who has since left this patch or is no longer a member.
        </p>
      {/if}
    {/if}
  {/if}
</div>

<style>
  .vote-section {
    padding: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
  }

  .vote-bar {
    position: relative;
    height: 8px;
    background: var(--color-overlay);
    border-radius: 4px;
    overflow: visible;
    display: flex;
    margin-bottom: 0.6rem;
  }

  .bar-fill {
    height: 100%;
    transition: width 300ms ease;
  }

  .approve-fill {
    background: var(--color-success);
    border-radius: 4px 0 0 4px;
  }

  .reject-fill {
    background: var(--color-error);
    border-radius: 0 4px 4px 0;
  }

  .quorum-marker {
    position: absolute;
    top: -3px;
    width: 2px;
    height: 14px;
    background: var(--color-text);
    opacity: 0.6;
    transform: translateX(-1px);
  }

  .vote-counts {
    display: flex;
    gap: 0.4rem;
    font-size: 0.82rem;
    margin-bottom: 0.4rem;
  }

  .approve-count { color: var(--color-success); font-weight: 500; }
  .reject-count { color: var(--color-error); font-weight: 500; }
  .abstain-count { color: var(--color-text-muted); }
  .sep { color: var(--color-text-muted); }

  .quorum-status {
    font-size: 0.78rem;
    margin-bottom: 0.25rem;
  }

  .quorum-met { color: var(--color-success); }
  .quorum-unmet { color: var(--color-accent); }

  .time-remaining {
    font-size: 0.78rem;
    margin-bottom: 0.75rem;
  }

  .vote-buttons {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
  }

  .vote-btn {
    flex: 1;
    padding: 0.6rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    font-size: 0.88rem;
    font-weight: 500;
    cursor: pointer;
    transition: all 150ms ease;
    text-align: center;
  }

  .vote-btn:hover:not(:disabled):not(.active) {
    border-color: var(--color-primary);
  }

  .vote-btn.approve.active {
    background: var(--color-success);
    border-color: var(--color-success);
    color: var(--color-on-success);
  }

  .vote-btn.reject.active {
    background: var(--color-error);
    border-color: var(--color-error);
    color: var(--color-on-error);
  }

  .vote-btn.abstain.active {
    background: var(--color-text-muted);
    border-color: var(--color-text-muted);
    color: var(--color-on-muted);
  }

  .terms-info {
    margin-top: 0.25rem;
    font-size: var(--lt-text-sm);
  }

  .terms-info summary {
    cursor: pointer;
  }

  .terms-list {
    margin: 0.5rem 0 0;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .terms-row {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0.25rem 1rem;
  }

  .terms-row dt {
    color: var(--color-text);
  }

  .terms-row dd {
    margin: 0;
  }

  .terms-note {
    margin: 0.5rem 0 0;
  }

  .my-vote {
    margin: 0.5rem 0 0;
    font-size: var(--lt-text-sm);
    font-weight: 500;
  }

  .threshold-info {
    font-size: 0.75rem;
    margin-bottom: 0.5rem;
  }

  .reason-form {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    margin-bottom: 0.75rem;
  }

  .reason-form p {
    margin: 0;
    font-size: 0.78rem;
  }

  .reason-actions {
    display: flex;
    gap: 0.5rem;
  }

  .closing-warning {
    font-size: 0.85rem;
    margin: 0 0 0.5rem;
  }

  .voter-names-note {
    margin: 0.5rem 0 0;
    font-size: 0.85rem;
  }

  .toggle-voters {
    border: none;
    background: none;
    color: var(--color-primary);
    font-size: 0.78rem;
    cursor: pointer;
    padding: 0;
  }

  .toggle-voters:hover {
    text-decoration: underline;
  }

  .voter-list {
    list-style: none;
    padding: 0;
    margin-top: 0.5rem;
    font-size: 0.82rem;
  }

  .voter-list li {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    padding: 0.25rem 0;
    border-bottom: 1px solid var(--color-border);
  }

  /* Grows so the value stays at the right edge whether or not the row
     carries a "not counted" note between them. */
  .voter-name {
    flex: 1;
  }

  .voter-list li:last-child {
    border-bottom: none;
  }

  /* Still legible, plainly secondary: the vote happened, it just no longer
     counts (docs/adr/044). */
  .voter-list li.uncounted .voter-name,
  .voter-list li.uncounted .voter-value {
    opacity: 0.55;
  }

  .voter-note {
    font-size: 0.78rem;
    white-space: nowrap;
  }

  .voter-list-note {
    margin-top: 0.5rem;
    font-size: 0.78rem;
  }


  .lt-spinner {
    border-top-color: currentColor;
  }
</style>
