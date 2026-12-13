<script>
  import { api } from '../lib/api.js';
  import { formatEventDate as formatDate, formatEventTime as formatTime } from '../lib/datetime.js';
  import { showToast } from '../stores/toast.svelte.js';

  let { slug, canReview, canGiveTrust, onreviewed } = $props();

  let submissions = $state([]);
  let decliningId = $state('');
  let declineNote = $state('');
  let reviewing = $state(false);

  $effect(() => {
    if (slug && canReview) loadSubmissions();
  });

  async function loadSubmissions() {
    try {
      const data = await api(`nodes/${slug}/event-submissions`);
      submissions = data.items || [];
    } catch {
      submissions = [];
    }
  }

  let trustOffer = $state({});
  let invitedSubmitters = $state({});
  let invitingSubmitter = $state(false);

  function submitterName(sub) {
    return sub.submitter_display_name || sub.submitter_username || 'this person';
  }

  // Membership offered beside the grant: an admin handing somebody the
  // calendar is shown, at that moment, that a say in the patch is also
  // theirs to offer. The existing invitation, which the person accepts.
  async function inviteSubmitter(sub) {
    if (invitingSubmitter || !sub.submitter_username) return;
    invitingSubmitter = true;
    try {
      await api(`nodes/${slug}/invitations`, { method: 'POST', body: { username: sub.submitter_username } });
      invitedSubmitters = { ...invitedSubmitters, [sub.created_by]: true };
      showToast('Invitation sent', 'success');
    } catch (e) {
      showToast(e.message || 'Could not invite', 'error');
    } finally {
      invitingSubmitter = false;
    }
  }

  async function review(id, action, note = '') {
    reviewing = true;
    try {
      const body = { action };
      if (note.trim()) body.note = note.trim();
      const reviewed = submissions.find((s) => s.id === id);
      if (action === 'approve' && canGiveTrust && trustOffer[id]) body.grant_trust = true;
      const res = await api(`events/${id}/review`, { method: 'PATCH', body });
      showToast(
        action !== 'approve'
          ? 'Suggestion declined'
          : res?.trust === 'granted' && reviewed
            ? `Event approved. ${submitterName(reviewed)} now posts here without review.`
            : 'Event approved',
        'success'
      );
      decliningId = '';
      declineNote = '';
      await Promise.all([loadSubmissions(), onreviewed()]);
    } catch (e) {
      showToast(e.message || 'Failed to review', 'error');
    } finally {
      reviewing = false;
    }
  }
</script>

{#if canReview && submissions.length > 0}
  <section class="suggested-section">
    <h3 class="suggested-title">Suggested events</h3>
    {#each submissions as sub (sub.id)}
      <div class="suggested-card">
        <div class="suggested-main">
          <span class="suggested-event-title">{sub.title}</span>
          <span class="suggested-meta lt-muted">
            {formatDate(sub.starts_at, sub.timezone)} &middot; {formatTime(sub.starts_at, sub.timezone)}
            {#if sub.location} &middot; {sub.location}{/if}
          </span>
          {#if sub.description}
            <p class="suggested-desc lt-muted">{sub.description}</p>
          {/if}
          <span class="suggested-meta lt-muted">
            Suggested by {sub.submitter_display_name || sub.submitter_username || 'unknown'}
          </span>
        </div>
        {#if canGiveTrust && sub.submitter_standing === 'none' && decliningId !== sub.id}
          <label class="trust-offer">
            <input
              type="checkbox"
              checked={trustOffer[sub.id] === true}
              onchange={(e) => { trustOffer = { ...trustOffer, [sub.id]: e.currentTarget.checked }; }}
              disabled={reviewing}
            />
            Let {submitterName(sub)} post events here without review
          </label>
        {:else if canGiveTrust && sub.submitter_standing === 'trusted'}
          <span class="suggested-meta lt-muted">{submitterName(sub)} now posts here without review.</span>
        {/if}
        {#if decliningId === sub.id}
          <div class="decline-form">
            <textarea
              class="lt-field"
              rows="2"
              placeholder="Note to the submitter (optional)"
              bind:value={declineNote}
              disabled={reviewing}
            ></textarea>
            <div class="suggested-actions">
              <button class="lt-btn lt-btn-danger lt-btn-sm" onclick={() => review(sub.id, 'reject', declineNote)} disabled={reviewing}>Decline</button>
              <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { decliningId = ''; declineNote = ''; }} disabled={reviewing}>Cancel</button>
            </div>
          </div>
        {:else}
          <div class="suggested-actions">
            <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => review(sub.id, 'approve')} disabled={reviewing}>Approve</button>
            <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { decliningId = sub.id; declineNote = ''; }} disabled={reviewing}>Decline</button>
            {#if canGiveTrust && sub.submitter_username && (sub.submitter_standing === 'none' || sub.submitter_standing === 'trusted')}
              {#if invitedSubmitters[sub.created_by]}
                <span class="suggested-meta lt-muted invite-aside">Invited to join</span>
              {:else}
                <button
                  type="button"
                  class="lt-btn lt-btn-link lt-btn-sm invite-aside"
                  onclick={() => inviteSubmitter(sub)}
                  disabled={invitingSubmitter}
                >Invite to join</button>
              {/if}
            {/if}
          </div>
        {/if}
      </div>
    {/each}
  </section>
{/if}

<style>
  /* Suggested events queue (docs/adr/026) */
  .suggested-section {
    margin-bottom: 1.5rem;
  }

  .suggested-title {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--color-text-muted);
    margin-bottom: 0.5rem;
  }

  .suggested-card {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.75rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    margin-bottom: 0.5rem;
  }

  .suggested-main {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }

  .suggested-event-title {
    font-size: 0.9rem;
    font-weight: 600;
  }

  .suggested-meta {
    font-size: 0.78rem;
  }

  .suggested-desc {
    font-size: 0.82rem;
    margin: 0.15rem 0;
    white-space: pre-wrap;
  }

  .suggested-actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .trust-offer {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.85rem;
  }

  .invite-aside {
    margin-left: auto;
  }

  .decline-form {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
</style>
