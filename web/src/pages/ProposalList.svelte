<script>
  import PersonName from '../components/PersonName.svelte';
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { timeLeft, timeLeftShort, formatDay } from '../lib/datetime.js';
  import { docLabel } from '../lib/docLabel.js';
  import { isDirectRow } from '../lib/proposalRow.js';
  import { senseRowWord } from '../lib/proposalRow.js';
  import { navigate } from '../stores/router.svelte.js';
  import { getPendingMembershipSlugs } from '../stores/memberships.svelte.js';

  import { isLoggedIn } from '../stores/auth.svelte.js';
  import VocabLabel from '../components/VocabLabel.svelte';
  import GovernanceShell from '../components/GovernanceShell.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let isMember = $derived(patch.value.isMember);
  let membershipRole = $derived(patch.value.membershipRole);
  let proposals = $state([]);
  let loading = $state(true);
  // The list is paged newest first, so a patch with more than twenty
  // proposals under a filter had its oldest ones simply missing from "All".
  let nextCursor = $state('');
  let loadingMore = $state(false);
  let followerPermissions = $derived(patch.value.followerPermissions);
  // Two different refusals that land on the same notice. The follower key is
  // workspace tidiness over a read that used to stay public (docs/adr/095);
  // the record setting is the read itself
  // (docs/adr/2026-09-18-the-default-should-match-the-assumption.md). The
  // nav drops this section for an outsider on a closed record, so reaching
  // here means a typed or shared URL — it still has to say why.
  let recordInsider = $derived(
    patch.value.isAdmin || membershipRole === 'member' || membershipRole === 'admin'
  );
  let recordWithheld = $derived(
    !recordInsider && patch.value.node?.public_governance_record === 'nobody'
  );
  let permissionDenied = $derived(
    recordWithheld || (membershipRole === 'follower' && followerPermissions?.proposals === false)
  );
  // An unanswered join request. The node payload gives a pending row no
  // role, so without asking the store by name a requester read "Follow or
  // join this patch to get started" about the patch they had just asked to
  // join (F-055).
  // The feed exists only where the patch itself publishes its record and is
  // public and active. The list's own `public_governance_record` says
  // whether the viewer may read it, which is not the same thing: a member of
  // a closed patch is told "everyone" about what they can read.
  let feedAvailable = $derived(
    patch.value.node?.public_governance_record === 'everyone' &&
    patch.value.node?.visibility === 'public' &&
    patch.value.node?.status === 'active'
  );
  let requestPending = $derived(getPendingMembershipSlugs().has(slug));
  let statusFilter = $state('open');
  // On an admin-decides patch an admin's new proposal is a change they
  // apply, and the button says so (docs/adr/041, docs/adr/092). The patch's
  // own role, not `isAdmin`, which is set for instance admins too.
  let adminDecides = $derived(patch.value.node?.governance_config?.decision_method === 'admin');
  let newLabel = $derived(adminDecides && membershipRole === 'admin' ? 'New change' : 'New Proposal');

  $effect(() => {
    if (slug) {
      loadProposals();
    }
  });

  async function loadProposals(after = '') {
    if (after) loadingMore = true;
    else loading = true;
    try {
      const params = new URLSearchParams();
      if (statusFilter && statusFilter !== 'all') params.set('status', statusFilter);
      if (after) params.set('after', after);
      const q = params.toString() ? `?${params}` : '';
      const data = await api(`nodes/${slug}/proposals${q}`);
      const items = data.items || [];
      proposals = after ? [...proposals, ...items] : items;
      nextCursor = data.next_cursor || '';
    } catch {
      if (!after) {
        proposals = [];
        nextCursor = '';
      }
    } finally {
      loading = false;
      loadingMore = false;
    }
  }

  function filterByStatus(status) {
    statusFilter = status;
    loadProposals();
  }

  function statusClass(status) {
    if (status === 'approved' || status === 'applied') return 'status-approved';
    if (status === 'rejected') return 'status-rejected';
    if (status === 'open') return 'status-open';
    // A closed sense check ended without a decision, as a lapse did.
    if (status === 'closed') return 'status-withdrawn';
    // Withdrawn, lapsed and unsettled all mean "ended without a decision":
    // muted, not red.
    if (status === 'withdrawn' || status === 'lapsed' || status === 'unsettled') return 'status-withdrawn';
    return '';
  }

  function typeLabel(type) {
    const labels = { amendment: 'Amendment', membership: 'Membership', action: 'Action', other: 'Other' };
    return labels[type] || type;
  }

  function timeRemaining(votingEndsAt) {
    const left = timeLeft(votingEndsAt);
    if (!left) return '';
    if (left.ended) return 'Voting ended';
    return `${timeLeftShort(left)} left`;
  }

  // A sense check's clock is not a vote's: nothing "ended" but the asking.
  function senseRemaining(votingEndsAt) {
    const left = timeLeft(votingEndsAt);
    if (!left) return '';
    if (left.ended) return 'closing';
    return `${timeLeftShort(left)} left`;
  }

  function voteTallyPercent(approve, reject) {
    const total = approve + reject;
    if (total === 0) return 50;
    return Math.round((approve / total) * 100);
  }

  // What the row calls the proposal's outcome. A lapsed vote carries the
  // schema's terminal "rejected" status (docs/adr/097) but nobody rejected
  // it, so the row says what happened instead of what the column holds. An
  // election that seated nobody carries the same status and is the same
  // absence — holdover, docs/adr/051 — under its own word.
  function rowStatus(p) {
    // A sense check is open, closed or withdrawn and never approved or
    // rejected (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
    if (p.sense_check) return senseRowWord(p);
    if (isDirectRow(p)) return 'applied';
    if (p.state === 'lapsed') return 'lapsed';
    if (p.state === 'unsettled') return 'unsettled';
    return p.status;
  }

  // What the row says, as against what it is.
  //
  // The two were one function, so the badge printed the state name. CONTEXT.md
  // has always said a lapse reads "not decided" on every surface, and this
  // surface said "lapsed"; the election-shaped sibling said "unsettled",
  // which a founder could not place — "Unsettled like unresolved? Unsettled
  // like still running?" Both are states that mean the thing ended and
  // decided nothing, and both now say so. The state keeps its name, which is
  // what statusClass and the filter still read (F-107).
  function rowLabel(p) {
    const st = rowStatus(p);
    if (st === 'lapsed') return 'not decided';
    if (st === 'unsettled') return 'nobody elected';
    return st;
  }
  // The state class stays the hook the filter and the tests read; the tone draws it.
  const STATUS_TONES = { 'status-approved': 'lt-tone-success', 'status-rejected': 'lt-tone-error', 'status-open': 'lt-tone-primary', 'status-withdrawn': 'lt-tone-muted' };
</script>

<GovernanceShell activeSection="proposals">
  {#snippet children()}
{#if permissionDenied}
  <div class="lt-empty">
    <p class="lt-empty-title">This content is only visible to members.</p>
    {#if requestPending}
      <p class="lt-muted">Your request to join is waiting on an admin.</p>
    {:else}
      <p class="lt-muted">Become a member to access proposals.</p>
    {/if}
  </div>
{:else}
<div class="lt-fade-in">
  <div>
      <div class="page-header">
        {#if feedAvailable}
          <a class="lt-btn lt-btn-link lt-btn-sm" href="{location.origin}/api/v1/nodes/{slug}/proposals.rss">Proposals feed (RSS)</a>
        {/if}
        {#if isMember && membershipRole !== 'follower'}
          <a
            href="/patches/{slug}/governance/new"
            class="lt-btn lt-btn-primary"
            onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/new`); }}
          >
            {newLabel}
          </a>
        {:else if requestPending}
          <p class="role-prompt lt-muted">Your request to join is waiting on an admin.</p>
        {:else if membershipRole === 'follower'}
          <p class="role-prompt lt-muted">Become a member to create proposals and vote.</p>
        {:else}
          <p class="role-prompt lt-muted">Follow or join this patch to get started.</p>
        {/if}
      </div>

      <!-- The chips filter by outcome, not by the status column
           (docs/adr/097, amended). A lapse and an unsettled contest both
           carry the schema's `rejected`, so a drawer labelled Rejected was
           opening onto three proposals nobody rejected — including the
           reader's own. Rejected now means rejected, and the fourth chip
           carries the two absences under the word both of them use. -->
      <div class="status-filters">
        {#each [['open', 'Open'], ['approved', 'Approved'], ['rejected', 'Rejected'], ['not_decided', 'Not decided'], ['all', 'All']] as [value, label]}
          <button
            class="lt-chip"
            aria-pressed={statusFilter === value}
            onclick={() => filterByStatus(value)}
          >
            {label}
          </button>
        {/each}
      </div>

      {#if loading}
        <p class="lt-muted" style="padding: 2rem 0; text-align: center;">Loading...</p>
      {:else if proposals.length === 0}
        <p class="lt-muted" style="padding: 2rem 0; text-align: center;">
          {#if statusFilter === 'not_decided'}
            Nothing here has lapsed or settled nothing.
          {:else if statusFilter && statusFilter !== 'all'}
            No {statusFilter} proposals.
          {:else}
            No proposals.
          {/if}
        </p>
      {:else}
        <div class="proposal-list">
          {#each proposals as proposal (proposal.id)}
            <a
              href="/patches/{slug}/governance/{proposal.id}"
              class="proposal-card lt-card"
              onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/${proposal.id}`); }}
            >
              <div class="proposal-info">
                <div class="proposal-title-row">
                  <h3>{proposal.title}</h3>
                  {#if proposal.sense_check}
                    <span class="type-badge">Sense check</span>
                  {:else if proposal.target_doc}
                    <span class="lt-pill lt-tone-primary">{isDirectRow(proposal) ? 'Change' : 'Amendment'}: {docLabel(proposal.target_doc)}</span>
                  {:else if proposal.removal}
                    <span class="type-badge">{proposal.removal === 'ban' ? 'Ban' : 'Removal'}</span>
                  {:else if proposal.proposal_type && proposal.proposal_type !== 'other'}
                    <span class="type-badge">{typeLabel(proposal.proposal_type)}</span>
                  {/if}
                </div>
                <div class="proposal-meta">
                  <!-- An election has no proposer (docs/adr/109): it says
                       what opened it, as its own page does, rather than
                       the name in the author column (F-137). -->
                  {#if proposal.election_phase}
                    <span class="lt-muted">opened by the election calendar</span>
                  {:else if proposal.author_name}
                    <span class="lt-muted">{isDirectRow(proposal) ? 'applied by' : 'by'} <PersonName name={proposal.author_name} username={proposal.author_username} patchName={proposal.author_patch_name} plain /></span>
                  {/if}
                  {#if proposal.state === 'awaiting_admin'}
                    <!-- No ballot and no clock (docs/adr/092): the row says
                         what it is waiting for instead of a time that is
                         not running. -->
                    <span class="lt-muted">waiting on the maintainer</span>
                  {:else if proposal.status === 'open' && proposal.voting_ends_at}
                    <span class="time-remaining">{proposal.sense_check ? senseRemaining(proposal.voting_ends_at) : timeRemaining(proposal.voting_ends_at)}</span>
                  {:else if proposal.status !== 'open' && !isDirectRow(proposal) && proposal.decided_at}
                    <!-- When it closed, which is the question this slot
                         answers on every other row ("6d left", "waiting on
                         the maintainer"). It used to repeat the outcome the
                         pill on the right already says, so a settled row
                         read "nobody elected [nobody elected]" (F-136). -->
                    <span class="lt-muted">closed {formatDay(proposal.decided_at)}</span>
                  {/if}
                </div>
                {#if (proposal.approve_count || 0) + (proposal.reject_count || 0) > 0}
                  <div class="vote-bar-container">
                    <div class="vote-bar">
                      <div class="vote-bar-fill approve" style="width: {voteTallyPercent(proposal.approve_count || 0, proposal.reject_count || 0)}%"></div>
                    </div>
                    <div class="vote-bar-labels">
                      <span class="approve-label">{proposal.approve_count || 0}</span>
                      <span class="reject-label">{proposal.reject_count || 0}</span>
                    </div>
                  </div>
                {/if}
              </div>
              <span class="lt-pill {statusClass(rowStatus(proposal))} {STATUS_TONES[statusClass(rowStatus(proposal))] || ''}">{rowLabel(proposal)}</span>
            </a>
          {/each}
        </div>
        {#if nextCursor}
          <button
            class="lt-btn lt-btn-secondary lt-btn-sm load-more"
            disabled={loadingMore}
            onclick={() => loadProposals(nextCursor)}
          >{loadingMore ? 'Loading...' : 'Load more'}</button>
        {/if}
      {/if}
    </div>
  </div>
{/if}
  {/snippet}
</GovernanceShell>

<style>

  .load-more {
    margin-top: 0.75rem;
  }

  .page-header {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: 0.75rem;
    margin-bottom: 1.5rem;
  }

  .role-prompt {
    font-size: 0.85rem;
  }

  .status-filters {
    display: flex;
    gap: 0.4rem;
    margin-bottom: 1.5rem;
  }

  .proposal-list {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .proposal-card {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    text-decoration: none;
    color: inherit;
    transition: border-color 150ms ease;
  }

  .proposal-card:hover {
    border-color: var(--color-primary);
    text-decoration: none;
  }

  .proposal-info {
    flex: 1;
    min-width: 0;
  }

  .proposal-title-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 0.2rem;
  }

  .proposal-info h3 {
    font-size: 1rem;
    margin: 0;
  }

  .type-badge {
    font-size: 0.7rem;
    padding: 0.1rem 0.4rem;
    border-radius: 4px;
    background: color-mix(in srgb, var(--color-primary) 10%, var(--color-surface));
    color: var(--color-primary);
    white-space: nowrap;
  }

  .proposal-meta {
    display: flex;
    gap: 0.75rem;
    font-size: 0.8rem;
    margin-bottom: 0.4rem;
  }

  .time-remaining {
    color: var(--color-accent);
    font-weight: 500;
  }

  .vote-bar-container {
    margin-top: 0.3rem;
  }

  .vote-bar {
    width: 100%;
    max-width: 200px;
    height: 6px;
    background: color-mix(in srgb, var(--color-error) 10%, var(--color-surface));
    border-radius: 3px;
    overflow: hidden;
  }

  .vote-bar-fill.approve {
    height: 100%;
    background: var(--color-success);
    border-radius: 3px;
    transition: width 300ms ease;
  }

  .vote-bar-labels {
    display: flex;
    justify-content: space-between;
    max-width: 200px;
    font-size: 0.7rem;
    margin-top: 0.15rem;
  }

  .approve-label {
    color: var(--color-success);
  }

  .reject-label {
    color: var(--color-error);
  }

  @media (max-width: 640px) {
    .page-header {
      flex-direction: column;
      gap: 1rem;
    }

    .status-filters {
      flex-wrap: wrap;
    }
  }

  /* A phone: one row that scrolls sideways, rather than wrapping and
     leaving "All" alone on a second line. */
  @media (max-width: 640px) {
    .status-filters {
      flex-wrap: nowrap;
      overflow-x: auto;
      scrollbar-width: none;
    }

    .status-filters .lt-chip {
    flex-shrink: 0;
    white-space: nowrap;
  }
  }
</style>
