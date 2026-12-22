<script>
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { refreshUnread } from '../stores/notifications.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import ConfirmAction from './ConfirmAction.svelte';
  import Skeleton from './Skeleton.svelte';

  let { slug, onChanged } = $props();

  let pendingMembers = $state([]);
  let loadingPending = $state(true);

  $effect(() => {
    if (slug) loadPendingMembers();
  });

  async function loadPendingMembers() {
    loadingPending = true;
    try {
      pendingMembers = await allPages(`nodes/${slug}/members`, { status: 'pending' });
    } catch {
      pendingMembers = [];
    } finally {
      loadingPending = false;
    }
  }

  async function approveMember(userId) {
    try {
      await api(`nodes/${slug}/members/${userId}`, {
        method: 'PATCH',
        body: { status: 'active' },
      });
      showToast('Member approved', 'success');
      // The server took the request's line out of every admin's bell
      // (F-045), so the badge is reconciled now rather than on the poll.
      await Promise.all([onChanged(), loadPendingMembers(), refreshUnread()]);
    } catch (e) {
      showToast(e.message || 'Failed to approve member', 'error');
    }
  }

  async function rejectMember(userId) {
    try {
      await api(`nodes/${slug}/members/${userId}`, {
        method: 'PATCH',
        body: { status: 'left' },
      });
      showToast('Request rejected', 'success');
      await Promise.all([onChanged(), loadPendingMembers(), refreshUnread()]);
    } catch (e) {
      showToast(e.message || 'Failed to reject member', 'error');
    }
  }
</script>

<!-- Pending Requests -->
<section class="members-section">
  <h3 class="section-heading">Pending Requests</h3>

  {#if loadingPending}
    <Skeleton lines={2} height="0.9rem" />
  {:else if pendingMembers.length === 0}
    <p class="lt-muted">No pending requests.</p>
  {:else}
    <ul class="member-list">
      {#each pendingMembers as member (member.user_id)}
        <li class="pending-row">
          <div class="lt-item member-row-main">
            <div class="lt-item-main member-info">
              <span class="member-name">{member.display_name || member.username}</span>
              <span class="lt-pill lt-tone-warning">pending</span>
              <!-- A follower's request sits beside their follow
                   (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
                   Rejecting it leaves them following, which is worth
                   knowing before answering. -->
              {#if member.role === 'follower'}
                <span class="lt-pill" title="Already follows this patch. Rejecting the request leaves them following.">follows</span>
              {/if}
            </div>
            <div class="lt-item-actions member-actions">
              <ConfirmAction
                label="Approve"
                confirmLabel="Approve"
                variant="default"
                onConfirm={() => approveMember(member.user_id)}
              />
              <ConfirmAction
                label="Reject"
                confirmLabel="Reject"
                variant="danger"
                onConfirm={() => rejectMember(member.user_id)}
              />
            </div>
          </div>
          {#if member.join_message}
            <!-- The join sheet's optional intro note (docs/adr/040) — quoted, never editable here. -->
            <p class="join-message">&ldquo;{member.join_message}&rdquo;</p>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .members-section {
    margin-bottom: 2rem;
  }

  .section-heading {
    font-size: 0.9rem;
    font-weight: 600;
    margin-bottom: 0.75rem;
    color: var(--color-text);
  }

  .member-list {
    list-style: none;
    padding: 0;
    margin: 0;
  }

  /* A row is Liquid Textile's .lt-item: the name keeps 14rem and the
     actions wrap under it when they cannot sit beside it, by the row's own
     width. A pending request is the row with its join note under it. */
  .pending-row {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.6rem 0;
  }

  .pending-row + .pending-row {
    border-top: 1px solid var(--color-border);
  }

  .member-row-main {
    padding: 0;
  }

  .join-message {
    font-size: 0.85rem;
    font-style: italic;
    color: var(--color-text-muted);
    margin: 0;
    padding-left: 0.1rem;
  }

  .member-info {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    min-width: 0;
  }

  .member-name {
    font-weight: 500;
    font-size: 0.9rem;
  }
</style>
