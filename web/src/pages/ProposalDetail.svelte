<script>
  import PersonName from '../components/PersonName.svelte';
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { docLabel } from '../lib/docLabel.js';
  import { allMembers } from '../lib/patchMembers.js';
  import { getParams, navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, getUser } from '../stores/auth.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import ErrorState from '../components/ErrorState.svelte';
  import MarkdownRenderer from '../components/MarkdownRenderer.svelte';
  import DiffView from '../components/DiffView.svelte';
  import CommentThread from '../components/CommentThread.svelte';
  import RevisionHistory from '../components/RevisionHistory.svelte';
  import ReviseProposal from '../components/ReviseProposal.svelte';
  import StructuredRulesDiff from '../components/StructuredRulesDiff.svelte';
  import ProposalStatusBanner from '../components/ProposalStatusBanner.svelte';
  import VoteSection from '../components/VoteSection.svelte';
  import SenseCheck from '../components/SenseCheck.svelte';
  import ProposalOutcomes from '../components/ProposalOutcomes.svelte';
  import ElectionPanel from '../components/ElectionPanel.svelte';
  import StickyVoteBar from '../components/StickyVoteBar.svelte';
  import MadeWithAI from '../components/MadeWithAI.svelte';
  import ReportButton from '../components/ReportButton.svelte';
  import { formatDay } from '../lib/datetime.js';
  const patch = getContext('patch');
  let patchIsAdmin = $derived(patch.value.isAdmin);
  // Commenting is the one governance act a follower holds (docs/adr/044), so
  // its gate is standing, not membership: CreateComment names all three roles
  // and admits `follower`. This used to read `isMember`, which happened to
  // work only because the node payload set it for followers too; now that
  // is_member means the membership (docs/adr/117), the gate has to say what
  // it actually meant. membershipRole is set for every active row and empty
  // for everyone else, so it is the standing test.
  let hasStanding = $derived(!!patch.value.membershipRole);

  // The sticky bar is for when the vote section has scrolled away. Shown
  // always, it sat on top of the section's own buttons on a phone: two
  // sets of vote buttons on one screen, the lower one half hidden.
  let voteSectionEl = $state(null);
  let voteSectionInView = $state(false);
  $effect(() => {
    const el = voteSectionEl;
    if (!el || typeof IntersectionObserver === 'undefined') {
      voteSectionInView = false;
      return;
    }
    const io = new IntersectionObserver(([entry]) => { voteSectionInView = entry.isIntersecting; });
    io.observe(el);
    return () => io.disconnect();
  });
  let proposalId = $derived(getParams().id || '');

  let proposal = $state(null);
  let loading = $state(true);
  let error = $state('');

  let user = $derived(getUser());
  let isAuthor = $derived(user && proposal && proposal.author_id === user.id);
  // The server says who may vote — `can_vote` is the same electorate condition
  // VoteOnProposal gates on (docs/adr/044). This was computed here from
  // membershipRole, which cannot see min_voting_tenure_days, so a member inside
  // the tenure window was offered the buttons and refused on click. The
  // electorate is not a thing the client can work out for itself.
  let canVote = $derived(isLoggedIn() && proposal?.can_vote === true);

  let effectiveState = $derived(
    proposal?.state || (proposal?.status === 'open' ? 'voting' : proposal?.status === 'passed' ? 'in_effect' : proposal?.status)
  );
  // A sense check asks and decides nothing (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
  // The server sends `sense_check` on it and on nothing else, and every
  // ballot field on it is inert, so the page shows no vote, no sticky bar and
  // no election for it.
  let isSense = $derived(proposal?.sense_check != null);
  let isVoting = $derived(effectiveState === 'voting' || (effectiveState === 'open' && proposal?.status === 'open'));

  let isRulesChange = $derived(
    proposal?.target_doc === 'governance-rules.json' || proposal?.target_doc === 'Governance Rules'
  );
  // A record born applied — no vote and no waiting, so the page shows an
  // applied change by its author, not a proposal (docs/adr/041).
  //
  // Born applied is the test, not "in effect with no voters". A member's
  // request the maintainer approved without asking anybody is in effect
  // with no voters too (docs/adr/092), and reading it that way credited the
  // change to its author: "Applied by" the member who asked. CreateProposal
  // stamps a direct change's applied_at with its own created_at
  // (settleApplied), so the two are equal exactly when nothing happened in
  // between; an approval is stamped when the maintainer decides.
  // Never an election: a contest can settle on no ballots too, and the
  // calendar opened it rather than anybody applying it (F-137).
  let isDirectChange = $derived(
    effectiveState === 'in_effect' &&
      !!proposal?.applied_at &&
      proposal.applied_at === proposal.created_at && !proposal?.election_phase
  );
  // The maintainer's patch (docs/adr/092): the server says whether this
  // proposal's tally is advice, and whether this viewer is the one who
  // decides. Neither is the client's to work out from a role.
  let advisory = $derived(proposal?.advisory === true);
  let canDecide = $derived(proposal?.can_decide === true);
  let hasBallots = $derived(
    (proposal?.approve_count || 0) + (proposal?.reject_count || 0) + (proposal?.abstain_count || 0) > 0
  );
  // Where a tally is worth showing: any vote in progress, and any settled
  // proposal that was actually voted on. A request the maintainer decided
  // without asking anybody has no tally, and an empty one would read as a
  // vote nobody turned up to.
  let showsTally = $derived(
    isVoting ||
      (effectiveState === 'awaiting_admin' && hasBallots) ||
      (['approved', 'in_effect', 'rejected', 'lapsed', 'passed'].includes(effectiveState) && (!advisory || hasBallots))
  );

  // An election is a proposal that carries candidates (docs/adr/051). Its
  // ballot is approval over a slate, not approve/reject on a question, so the
  // ordinary vote section is replaced rather than sitting alongside it.
  let isElection = $derived(!!proposal?.election_phase);
  // What happens next is kept on a settled proposal, and never on an election
  // or a removal. Shown when there is a note to read or the viewer may write one.
  let showsOutcomes = $derived(
    !!proposal && (proposal.status === 'approved' || proposal.status === 'rejected' || (isSense && effectiveState === 'sounded')) &&
    !isElection && !proposal.removal &&
    ((proposal.outcomes?.length ?? 0) > 0 || proposal.can_add_outcome === true)
  );
  // Nominating is a member act, like raising a proposal — the same gate, and
  // never a follower's. Not `is_member`, which the node payload sets for
  // followers too.
  let canNominate = $derived(
    patch.value.membershipRole === 'member' || patch.value.membershipRole === 'admin'
  );
  // "Raise as a proposal" is the same member act as the New Proposal button.
  // A sense check is never promoted: this opens a new form, and the proposal
  // it makes is born voting on today's terms (docs/adr/048).
  let canRaise = $derived(canNominate && isSense && (effectiveState === 'sounding' || effectiveState === 'sounded'));
  let hasAmendment = $derived(
    proposal?.target_doc && proposal?.current_doc_content != null && proposal?.proposed_body != null
  );
  // A settled proposal is diffed against the text it was made against, which
  // the server reads from the charter's history: once a change applies, the
  // live text is the proposed body and a diff against it shows nothing. Only
  // a pending proposal compares with the live text (what applying would
  // change now).
  let settledDiff = $derived(proposal?.prior_doc_content != null || proposal?.prior_doc_unavailable === true);
  let diffBase = $derived(settledDiff ? proposal?.prior_doc_content : proposal?.current_doc_content);
  let changeApplied = $derived(effectiveState === 'in_effect');

  // The author may reword an open proposal, and only through a revision,
  // which keeps the earlier text (CreateRevision). Never an election: its
  // named author stands in for the calendar that opened it (docs/adr/051),
  // and the server refuses that too.
  let canRevise = $derived(!!isAuthor && proposal?.status === 'open' && !proposal?.election_phase);
  let revising = $state(false);

  async function handleRevised() {
    revising = false;
    await refreshAfterVote();
  }

  // Tabs.
  let activeTab = $state('overview');
  // The server's count until the thread has loaded, then the thread's own,
  // so posting a comment moves the badge without reloading the proposal.
  let threadCount = $state(null);
  // The comment the discussion scrolls to when it opens from a "Reason" link.
  let focusCommentId = $state(null);

  let tabs = $derived.by(() => {
    const t = [{ id: 'overview', label: 'Overview' }];
    if (hasAmendment) t.push({ id: 'changes', label: 'Changes' });
    t.push({ id: 'discussion', label: 'Discussion', count: threadCount ?? proposal?.comment_count ?? 0 });
    t.push({ id: 'history', label: 'History' });
    return t;
  });

  $effect(() => {
    if (proposalId) loadProposal();
  });

  $effect(() => {
    if (proposal) {
      patch.value.setBreadcrumbExtra?.([{ label: proposal.title }]);
    }
    return () => patch.value.setBreadcrumbExtra?.([]);
  });

  // Everybody who could be put forward in this contest (docs/adr/107).
  // Loaded only while nominations are open, and only for somebody who may
  // nominate — the picker is the only thing that uses it.
  let electionMembers = $state([]);

  async function loadProposal() {
    loading = true;
    error = '';
    threadCount = null;
    revising = false;
    try {
      proposal = await api(`proposals/${proposalId}`);
    } catch (e) {
      error = e.message || 'Failed to load proposal';
      proposal = null;
    } finally {
      loading = false;
    }
    if (proposal?.election_phase === 'nominating' && canNominate) {
      loadElectionMembers();
    } else {
      electionMembers = [];
    }
  }

  // Every page, through allMembers, because the members endpoint is paged
  // (docs/adr/095) and a picker that stops at twenty silently hides the
  // twenty-first person from nomination. The page token goes back as
  // `after`, the name parsePaginationParams reads. Sent as `cursor` it was
  // ignored, every request returned page one, and the hundred-and-first
  // member could not be nominated (#367).
  async function loadElectionMembers() {
    const slug = patch.value.slug;
    if (!slug) return;
    try {
      // Anyone the server would accept as a candidate: an active member or
      // admin of this patch. A follower is not on the ladder.
      electionMembers = (await allMembers(slug)).filter((m) => m.role === 'member' || m.role === 'admin');
    } catch {
      // The picker is missing and nothing else is; standing still works.
      electionMembers = [];
    }
  }

  // A vote moves the counts at once and then the page asks the server what
  // it actually holds.
  //
  // Moving the counts alone left the voters list on its pre-vote snapshot
  // for the rest of the session, so the page said two things at once: the
  // tally counted you and the list of who voted did not. Two people hit it
  // the same afternoon. "The 'Show voters' button still says (2) after my
  // vote went in." — "'Hide voters (1), Ivo Petran approve': one name, and
  // it isn't mine, under a count that says two... The count says yes. The
  // voters list says no." (F-049)
  //
  // The optimistic bump stays, because the number should move under the
  // finger that pressed the button; the refresh is what makes the rest of
  // the page agree with it a moment later.
  function handleVote(value) {
    const prev = proposal.my_vote;
    proposal.my_vote = value;
    proposal.approve_count = (proposal.approve_count || 0) + (value === 'approve' ? 1 : 0) - (prev === 'approve' ? 1 : 0);
    proposal.reject_count = (proposal.reject_count || 0) + (value === 'reject' ? 1 : 0) - (prev === 'reject' ? 1 : 0);
    proposal.abstain_count = (proposal.abstain_count || 0) + (value === 'abstain' ? 1 : 0) - (prev === 'abstain' ? 1 : 0);
    refreshAfterVote();
  }

  // Refetch without the loading flag: loadProposal() swaps the page for a
  // skeleton, and blanking the proposal somebody just voted on is a worse
  // answer than the stale list was. A failure here leaves the optimistic
  // counts standing, which is right — the vote landed, and a refresh that
  // did not is no reason to tell the reader otherwise.
  async function refreshAfterVote() {
    try {
      proposal = await api(`proposals/${proposalId}`);
      // The server's comment count again: a reject's reason is a new comment
      // the thread has not loaded.
      threadCount = null;
    } catch {
      /* keep what we have */
    }
  }

  function handleStateChange(newState) {
    if (proposal) {
      proposal.state = newState;
      proposal.status = newState;
    }
    loadProposal();
  }
</script>

<div class="proposal-page lt-fade-in">
  {#if loading}
    <div style="padding: 2rem 0;">
      <Skeleton lines={1} height="2rem" width="60%" />
      <div style="margin-top: 1rem;">
        <Skeleton lines={4} height="0.9rem" />
      </div>
    </div>
  {:else if error}
    <ErrorState message={error} retry={loadProposal} />
  {:else if proposal}

    <!-- Status banner — always visible -->
    <ProposalStatusBanner
      state={effectiveState}
      status={proposal.status}
      isAdmin={patchIsAdmin}
      isAuthor={isAuthor}
      proposalId={proposal.id}
      votingEndsAt={proposal.voting_ends_at}
      approveCount={proposal.approve_count || 0}
      rejectCount={proposal.reject_count || 0}
      abstainCount={proposal.abstain_count || 0}
      directChange={isDirectChange}
      {canVote}
      {advisory}
      {canDecide}
      declinedBy={proposal.declined_by || ''}
      electionPhase={proposal.election_phase || ''}
      nominationsCloseAt={proposal.nominations_close_at || null}
      onStateChange={handleStateChange}
    />

    <!-- Title + meta — always visible -->
    {#if revising}
      <ReviseProposal
        proposalId={proposal.id}
        title={proposal.title}
        body={proposal.body || ''}
        {hasBallots}
        clearsAnswers={isSense && (proposal.sense_check?.answered || 0) > 0}
        onSaved={handleRevised}
        onCancel={() => (revising = false)}
      />
    {/if}
    <div class="proposal-header">
      <h1>{proposal.title}</h1>
      <div class="proposal-meta">
        {#if proposal.removal}
          <span class="type-badge">{proposal.removal.kind === 'ban' ? 'ban' : 'removal'}</span>
        {:else if isSense}
          <span class="type-badge">Sense check</span>
        {:else if proposal.proposal_type && proposal.proposal_type !== 'other'}
          <span class="type-badge">{proposal.proposal_type === 'amendment' ? 'Amendment' : proposal.proposal_type}</span>
        {/if}
        {#if proposal.target_doc}
          <span class="target-badge">to {docLabel(proposal.target_doc)}</span>
        {/if}
        <!-- An election has no proposer (docs/adr/109). It used to wear the
             longest-standing admin's name, so a contest a timer opened at
             four in the morning read "Proposed by Priya Natarajan" on a
             public page while Priya was nine months away. Keyed on the
             election itself rather than on the author id, so contests raised
             before the calendar started signing them read right too. -->
        {#if proposal.election_phase}
          <span class="lt-muted">Opened by this patch&rsquo;s election calendar</span>
        {:else if isSense}
          <span class="lt-muted">Asked by {proposal.author_name || 'unknown'}</span>
        {:else}
          <span class="lt-muted">{isDirectChange ? 'Applied by' : 'Proposed by'} <PersonName name={proposal.author_name} username={proposal.author_username} patchName={proposal.author_patch_name} fallback="unknown" /></span>
        {/if}
        <span class="lt-muted">{formatDay(proposal.created_at)}</span>
        <MadeWithAI value={proposal.ai_use} />
        {#if canRevise && !revising}
          <button class="lt-btn-link" onclick={() => (revising = true)}>Edit</button>
        {/if}
        <ReportButton entityType="proposal" entityId={proposal.id} entityName={proposal.title} />
      </div>
    </div>

    <!-- Tab bar -->
    <div class="tab-bar">
      {#each tabs as tab}
        <button
          class="tab"
          class:active={activeTab === tab.id}
          onclick={() => activeTab = tab.id}
        >
          {tab.label}
          {#if tab.count > 0}<span class="tab-count">{tab.count}</span>{/if}
        </button>
      {/each}
    </div>

    <!-- Tab content -->
    <div class="tab-content">

      {#if activeTab === 'overview'}
        <!-- Who a nomination is about, and what passing it does (F-042).
             The page named nobody: a member standing for a seat, or put
             forward by an admin, was a title and an Approve button. -->
        <!-- A removal is the other proposal about a person, and says what
             it does instead (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md). -->
        {#if proposal.removal && proposal.target_user_name}
          <p class="nominee-line">
            {#if proposal.removal.kind === 'ban'}
              If this passes, <PersonName name={proposal.target_user_name} username={proposal.target_user_username} patchName={proposal.target_user_patch_name} /> is banned from this patch{proposal.removal.ban_days ? ` for ${proposal.removal.ban_days} day${proposal.removal.ban_days === 1 ? '' : 's'}` : ''}, and can't join, follow or ask to join until the ban ends.
            {:else}
              If this passes, <PersonName name={proposal.target_user_name} username={proposal.target_user_username} patchName={proposal.target_user_patch_name} /> is removed from this patch, and can come back the way anyone joins it.
            {/if}
            They don't vote on it.
            {#if proposal.removal.interim_ban}
              An admin banned them while the vote runs. If it doesn't pass, they are back as they were.
            {/if}
          </p>
        {:else if proposal.proposal_type === 'membership' && proposal.target_user_id && proposal.target_user_name}
          <p class="nominee-line">
            {#if proposal.target_user_id === proposal.author_id}
              <PersonName name={proposal.target_user_name} username={proposal.target_user_username} patchName={proposal.target_user_patch_name} /> is standing for admin.
            {:else}
              <PersonName name={proposal.author_name} username={proposal.author_username} patchName={proposal.author_patch_name} fallback="An admin" /> nominated <PersonName name={proposal.target_user_name} username={proposal.target_user_username} patchName={proposal.target_user_patch_name} /> for admin.
            {/if}
            If this passes, they become an admin.
          </p>
        {/if}
        <!-- Body / rationale -->
        {#if proposal.body}
          <section class="proposal-section">
            <h2>{isSense ? 'The question' : 'Why this change'}</h2>
            <div class="proposal-body">
              <MarkdownRenderer content={proposal.body} />
            </div>
          </section>
        {/if}

        <!-- The document this proposal edits was adopted at a meeting after
             the draft was written, so the diff below compares against a text
             that has moved (docs/adr/053). An attestation checks no base on
             purpose — a community's own text should win over a draft — and
             this is the notice that trade owes the draft's readers. -->
        {#if proposal.ground_moved}
          <section class="proposal-section">
            <div class="ground-moved">
              This document was adopted at a meeting{proposal.ground_moved_at ? ` on ${formatDay(proposal.ground_moved_at)}` : ''},
              after this was drafted. The changes below compare against the older text.
            </div>
          </section>
        {/if}

        <!-- Inline diff summary for amendments (compact, links to Changes tab) -->
        {#if hasAmendment}
          <section class="proposal-section">
            <div class="changes-summary">
              <span class="lt-muted">This {isDirectChange ? 'change' : 'proposal'} modifies <strong>{docLabel(proposal.target_doc)}</strong></span>
              <button class="lt-btn-link" onclick={() => activeTab = 'changes'}>View changes</button>
            </div>
          </section>
        {:else if proposal.doc_text_hidden}
          <!-- The target charter is members only, so the diff text was
               withheld server-side (docs/adr/036). Say so rather than
               rendering a proposal that looks like it changes nothing. -->
          <section class="proposal-section">
            <div class="changes-summary">
              <span class="lt-muted">
                This proposal modifies a members-only document. The text of the
                change is visible to members.
              </span>
            </div>
          </section>
        {/if}

        <!-- An election runs its own contest: nominations, then an approval
             ballot over the slate (docs/adr/051). -->
        {#if isElection}
          <ElectionPanel
            proposal={proposal}
            canVote={canVote}
            canNominate={canNominate}
            members={electionMembers}
            onChanged={loadProposal}
          />
        {/if}

        <!-- Vote section — a direct change was never voted on, and an election
             counts approvals over a slate rather than yes/no on a question -->
        <!-- A sense check has counts and no ballot, so it replaces the vote
             section rather than sitting beside it. -->
        {#if isSense}
          <section class="proposal-section">
            <h2>Sense check</h2>
            <SenseCheck proposalId={proposal.id} sense={proposal.sense_check} onChanged={refreshAfterVote} />
            {#if canRaise}
              <p class="raise-line">
                <button class="lt-btn lt-btn-secondary" onclick={() => navigate(`/patches/${patch.value.slug}/governance/new?from_proposal=${encodeURIComponent(proposal.id)}`)}>Raise as a proposal</button>
              </p>
            {/if}
          </section>
        {/if}

        {#if !isSense && !isElection && !isDirectChange && showsTally}
          <section class="proposal-section" bind:this={voteSectionEl}>
            <h2>{advisory ? 'Advisory vote' : 'Vote'}</h2>
            <VoteSection
              proposalId={proposal.id}
              approveCount={proposal.approve_count || 0}
              rejectCount={proposal.reject_count || 0}
              abstainCount={proposal.abstain_count || 0}
              electorateSize={proposal.eligible_voters || 0}
              terms={proposal.voting_terms}
              tenureDays={proposal.tenure_days || 0}
              voteEligibleAt={proposal.vote_eligible_at || ''}
              openedAt={proposal.created_at}
              userVote={proposal.my_vote}
              couldHaveVoted={proposal.could_have_voted === true}
              closesOnTurnout={proposal.closes_on_turnout === true}
              closingBallots={proposal.closing_ballots || []}
              rejectNeedsReason={proposal.reject_needs_reason === true}
              myReasonCommentId={proposal.my_reason_comment_id || null}
              onShowReason={(id) => { focusCommentId = id; activeTab = 'discussion'; }}
              votingEndsAt={proposal.voting_ends_at}
              showTimeLeft={false}
              state={effectiveState}
              voters={proposal.voters || []}
              voterNames={proposal.voter_names || 'shown'}
              {canVote}
              {advisory}
              proposalType={proposal.proposal_type || ''}
              onVote={handleVote}
            />
          </section>
        {/if}

        {#if showsOutcomes}
          <section class="proposal-section">
            <h2>What happens next</h2>
            <ProposalOutcomes
              proposalId={proposal.id}
              outcomes={proposal.outcomes || []}
              canAdd={proposal.can_add_outcome === true}
              onChanged={refreshAfterVote}
            />
          </section>
        {/if}

      {:else if activeTab === 'changes'}
        <section class="proposal-section changes-tab">
          {#if diffBase == null}
            <p class="lt-muted">The text from before this proposal is not in this patch's history, so its changes cannot be shown.</p>
          {:else if isRulesChange}
            <StructuredRulesDiff
              currentRules={JSON.parse(diffBase)}
              proposedRules={JSON.parse(proposal.proposed_body)}
              heading={changeApplied ? 'Rule changes' : undefined}
            />
          {:else}
            <div class="doc-version-label lt-muted">
              {docLabel(proposal.target_doc)}
            </div>
            <DiffView
              oldText={diffBase}
              newText={proposal.proposed_body}
              oldLabel={changeApplied ? 'Before' : settledDiff ? 'When proposed' : 'Current'}
              newLabel={changeApplied ? 'After' : 'Proposed'}
            />
          {/if}
        </section>

      {:else if activeTab === 'discussion'}
        <section class="proposal-section">
          <CommentThread proposalId={proposal.id} slug={patch.value.slug} isMember={hasStanding} isAdmin={!!patchIsAdmin} publicThread={patch.value.node?.public_governance_record === 'everyone' && !proposal.removal} focusId={focusCommentId} oncount={(n) => (threadCount = n)} />
        </section>

      {:else if activeTab === 'history'}
        <section class="proposal-section">
          <RevisionHistory
            proposalId={proposal.id}
            title={proposal.title}
            body={proposal.body}
            proposedBody={proposal.proposed_body || ''}
            updatedAt={proposal.updated_at}
          />
        </section>
      {/if}
    </div>

  {/if}
</div>

<!-- Sticky vote bar — only on overview tab during voting, and never on an
     election: approve/reject on a slate is not a question anyone asked, and
     the bar posts to the ordinary vote endpoint, which would write a ballot
     an election never counts (docs/adr/051).
     Nor where this viewer's ballot would close the vote: the bar shows only
     once the panel has scrolled away, and the panel is where the warning is
     (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
     Nor where a reject must say why: the bar posts a bare value, and the
     reason is a form only the panel has (docs/adr/2026-12-06-a-reject-under-consensus-says-why.md). -->
{#if proposal && !isSense && !isElection && isVoting && canVote && activeTab === 'overview' && !(proposal.closing_ballots?.length > 0) && !proposal.reject_needs_reason}
  <StickyVoteBar
    proposalId={proposal.id}
    approveCount={proposal.approve_count || 0}
    rejectCount={proposal.reject_count || 0}
    abstainCount={proposal.abstain_count || 0}
    userVote={proposal.my_vote}
    votingEndsAt={proposal.voting_ends_at}
    visible={!voteSectionInView}
    onVote={handleVote}
  />
{/if}

<style>
  .proposal-page {
    max-width: var(--pw-measure-wide);
  }

  .proposal-header {
    margin-bottom: 1rem;
  }

  .proposal-header h1 {
    font-size: 1.4rem;
    margin-bottom: 0.4rem;
  }

  .proposal-meta {
    display: flex;
    gap: 0.6rem;
    align-items: center;
    font-size: 0.82rem;
    flex-wrap: wrap;
  }

  .type-badge {
    font-size: 0.72rem;
    padding: 0.15rem 0.5rem;
    border-radius: 4px;
    background: color-mix(in srgb, var(--color-primary) 10%, var(--color-surface));
    color: var(--color-primary);
    font-weight: 500;
    text-transform: capitalize;
  }

  .target-badge {
    font-size: 0.72rem;
    padding: 0.15rem 0.5rem;
    border-radius: 4px;
    background: color-mix(in srgb, var(--color-accent) 10%, var(--color-surface));
    color: var(--color-accent);
    font-weight: 500;
    text-transform: capitalize;
  }

  /* Tab bar */
  .tab-bar {
    display: flex;
    gap: 0;
    border-bottom: 1px solid var(--color-border);
    margin-bottom: 1.25rem;
  }

  .tab {
    padding: 0.6rem 1rem;
    border: none;
    background: none;
    font-size: 0.85rem;
    font-weight: 500;
    color: var(--color-text-muted);
    cursor: pointer;
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
    transition: color 150ms ease, border-color 150ms ease;
  }

  .tab:hover {
    color: var(--color-text);
  }

  .tab.active {
    color: var(--color-primary);
    border-bottom-color: var(--color-primary);
    font-weight: 600;
  }

  .tab-count {
    display: inline-block;
    margin-left: 0.35rem;
    padding: 0.05rem 0.4rem;
    border-radius: 999px;
    background: var(--color-overlay);
    font-size: 0.7rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  /* Tab content */
  .tab-content {
    padding-bottom: 2rem;
  }

  .proposal-section {
    padding: 0.75rem 0;
  }

  .raise-line {
    margin: 0.75rem 0 0;
  }

  .nominee-line {
    font-size: 0.92rem;
    margin: 0.75rem 0 0;
  }

  .proposal-section + .proposal-section {
    border-top: 1px solid var(--color-border);
    padding-top: 1.25rem;
  }

  .proposal-section h2 {
    font-size: 0.88rem;
    font-weight: 600;
    color: var(--color-text-muted);
    margin-bottom: 0.75rem;
    text-transform: uppercase;
    letter-spacing: 0.03em;
  }

  .ground-moved {
    font-size: 0.85rem;
    line-height: 1.5;
    padding: 0.6rem 0.85rem;
    border-radius: var(--radius);
    border: 1px solid var(--color-accent);
    background: color-mix(in srgb, var(--color-accent) 6%, var(--color-surface));
  }

  /* The reviewed document is the section's content — it can't move, so it
     isn't a card (docs/adr/038), the same call as the charter's body. The
     box is gone; the prose is bounded to a reading measure because the
     page itself is --pw-measure-wide for the diff tab, which is far too
     wide for body text. */
  .proposal-body {
    max-width: var(--pw-measure);
    font-size: 0.92rem;
    line-height: 1.7;
  }

  .proposal-body :global(p:first-child) { margin-top: 0; }
  .proposal-body :global(p:last-child) { margin-bottom: 0; }

  .changes-summary {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 0.6rem 0.85rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    font-size: 0.85rem;
  }

  .changes-tab {
    padding-top: 0;
  }

  .doc-version-label {
    padding: 0.5rem 0.75rem;
    font-size: 0.78rem;
    text-transform: capitalize;
    border-bottom: 1px solid var(--color-border);
    background: var(--color-bg);
  }

  /* Room for the sticky vote bar, which is `position: fixed; bottom: 0` at
     every width. This padding lived inside the 640px query, so on a desktop
     window the bar sat on top of the end of the page — which is exactly
     where VoteSection puts its buttons and the line stating the rule the
     vote is judged by: "the bar sits on top of the real vote buttons and
     the 'Consensus' line, so I read the warning in two halves" (F-050). */
  .proposal-page {
    padding-bottom: 100px;
  }

  @media (max-width: 640px) {

    .proposal-header h1 {
      font-size: 1.2rem;
    }

    .tab {
      padding: 0.5rem 0.65rem;
      font-size: 0.8rem;
    }
  }

  /* The link keeps its two words together and drops under the sentence
     when there isn't room beside it. */
  .changes-summary {
    flex-wrap: wrap;
    gap: 0.25rem 0.75rem;
  }

  .changes-summary .lt-btn-link {
    white-space: nowrap;
  }
</style>
