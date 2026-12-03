<script>
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { adminInboxChanged } from '../stores/adminInbox.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import { formatDay as formatDate } from '../lib/datetime.js';
  import { navigate } from '../stores/router.svelte.js';
  import ConfirmAction from '../components/ConfirmAction.svelte';

  let claims = $state([]);
  let awaitingSetup = $state([]);
  let loading = $state(true);

  $effect(() => { loadClaims(); });

  // Two queues, because approval is not the end of a claim (docs/adr/039).
  // Approving moves a claim out of review and hands the claimant a 14-day
  // right to finish setup; until they do, the patch still reads unclaimed to
  // everyone. This panel used to list 'pending' only, so an approval left no
  // trace on any surface an admin could return to — the claim vanished from
  // here, the patch page kept saying no one runs it, and the toast was the
  // whole record. The second section is that missing trace.
  async function loadClaims() {
    loading = true;
    // Both queues whole: a claim on page two of a review queue is a claim
    // nobody is told is waiting.
    const [pending, approved] = await Promise.all([
      allPages('admin/claims').catch(() => []),
      allPages('admin/claims', { status: 'approved' }).catch(() => []),
    ]);
    claims = pending;
    awaitingSetup = approved;
    loading = false;
  }

  async function handleAction(id, action) {
    try {
      await api(`admin/claims/${id}`, { method: 'PATCH', body: { action } });
      adminInboxChanged();
      // Approval doesn't transfer ownership by itself (docs/adr/039) — it
      // grants a single-use, expiring right to enter setup, which is where
      // the claimant actually becomes admin.
      showToast(action === 'approve' ? 'Claim approved. The claimant can now complete setup.' : 'Claim rejected', 'success');
      await loadClaims();
    } catch (e) {
      showToast(e.message || 'Failed', 'error');
    }
  }

</script>

<div class="lt-fade-in">
  <h1>Patch Claims</h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">Users requesting ownership of unclaimed patches.</p>

  {#if loading}
    <Skeleton lines={4} height="1rem" />
  {:else if claims.length === 0 && awaitingSetup.length === 0}
    <p class="lt-muted">No open claims.</p>
  {:else}
    {#if claims.length > 0}
    <h2 class="queue-heading">Awaiting review</h2>
    <div class="claim-list">
      {#each claims as claim (claim.id)}
        <div class="claim-card lt-card">
          <div class="claim-header">
            <h3>
              <a
                href="/patches/{claim.node_slug}"
                class="claim-patch"
                onclick={(e) => { e.preventDefault(); navigate(`/patches/${claim.node_slug}`); }}
              >{claim.node_name}</a>
            </h3>
            <span class="lt-tag">{claim.method}</span>
          </div>
          <!-- One fact per line on a phone: the domain and the email are the
               evidence being weighed, and run together they were one muted
               wrapped sentence. -->
          <div class="claim-meta lt-muted">
            <span>Claimed by {claim.claimant_display_name || claim.claimant_username}</span><span class="sep">{' · '}</span><span>{formatDate(claim.created_at)}</span>
            {#if claim.verification_domain}
              <span class="sep">{' · '}</span><span class="fact">verified domain: {claim.verification_domain}</span>
            {/if}
            {#if claim.email}
              <span class="sep">{' · '}</span><span class="fact">email: {claim.email}</span>
            {/if}
          </div>
          {#if claim.evidence}
            <p class="claim-evidence">{claim.evidence}</p>
          {/if}
          <!-- Reject asks first: side by side with Approve, one mis-tap used
               to refuse somebody their patch. -->
          <div class="claim-actions">
            <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => handleAction(claim.id, 'approve')}>Approve</button>
            <ConfirmAction
              label="Reject"
              confirmLabel="Reject"
              variant="danger"
              onConfirm={() => handleAction(claim.id, 'reject')}
            />
          </div>
        </div>
      {/each}
    </div>
    {/if}

    {#if awaitingSetup.length > 0}
      <h2 class="queue-heading">Approved, awaiting setup</h2>
      <p class="lt-muted queue-note">
        Cleared to claim. Each patch stays unclaimed until its claimant
        submits setup, which is where it becomes active and they become
        admin. An approval that runs out simply makes the patch claimable
        again.
      </p>
      <div class="claim-list">
        {#each awaitingSetup as claim (claim.id)}
          <div class="claim-card lt-card">
            <div class="claim-header">
              <h3>{claim.node_name}</h3>
              <span class="lt-tag">{claim.method}</span>
            </div>
            <div class="claim-meta lt-muted">
              Claimed by {claim.claimant_display_name || claim.claimant_username}
              {#if claim.setup_expires_at}
                {' · '}approval expires {formatDate(claim.setup_expires_at)}
              {/if}
            </div>
          </div>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  h1 {
    font-size: 1.2rem;
    margin-bottom: 0.25rem;
  }

  .claim-list {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .queue-heading {
    font-size: 0.75rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--color-text-muted);
    font-weight: 600;
    margin-bottom: 0.5rem;
  }

  .claim-list + .queue-heading {
    margin-top: 1.5rem;
  }

  .queue-note {
    font-size: 0.8rem;
    margin-bottom: 0.75rem;
  }

  .claim-header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 0.25rem;
  }

  .claim-header h3 {
    font-size: 1rem;
  }

  .claim-meta {
    font-size: 0.78rem;
    margin-bottom: 0.5rem;
  }

  .claim-evidence {
    font-size: 0.85rem;
    padding: 0.5rem 0.75rem;
    background: var(--color-bg);
    border-radius: var(--radius);
    margin-bottom: 0.5rem;
  }

  .claim-actions {
    display: flex;
    gap: 0.5rem;
  }


  .claim-patch {
    color: inherit;
  }

  .claim-actions {
    flex-wrap: wrap;
  }

  @media (max-width: 640px) {
    .claim-meta .fact {
      display: block;
      color: var(--color-text);
    }

    .claim-meta .sep:has(+ .fact) {
      display: none;
    }
  }
</style>
