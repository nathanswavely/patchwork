<script>
  import { api } from '../lib/api.js';
  import { formatDay } from '../lib/datetime.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { navigate } from '../stores/router.svelte.js';
  import ConfirmAction from './ConfirmAction.svelte';
  import Skeleton from './Skeleton.svelte';

  let { slug, bannedMembers, loadingBanned, onChanged } = $props();

  let showBanned = $state(false);

  async function liftBan(member) {
    try {
      await api(`nodes/${slug}/members/${member.user_id}`, {
        method: 'PATCH',
        body: { status: 'left' },
      });
      showToast('Ban lifted', 'success');
      await onChanged();
    } catch (e) {
      showToast(e.message || 'Failed to lift the ban', 'error');
    }
  }
</script>

<!-- Banned Members -->
{#if bannedMembers.length > 0 || showBanned}
  <section class="members-section">
    <button class="section-toggle" onclick={() => showBanned = !showBanned}>
      <h3 class="section-heading">
        Banned ({bannedMembers.length})
        <span class="toggle-caret">{showBanned ? '\u25B2' : '\u25BC'}</span>
      </h3>
    </button>

    {#if showBanned}
      {#if loadingBanned}
        <Skeleton lines={2} height="0.9rem" />
      {:else if bannedMembers.length === 0}
        <p class="lt-muted">Nobody is banned.</p>
      {:else}
        <ul class="member-list">
          {#each bannedMembers as member (member.user_id)}
            <li class="lt-item member-row">
              <div class="lt-item-main member-info">
                <span class="member-name">{member.display_name || member.username}</span>
                <span class="lt-pill lt-tone-error">banned</span>
                {#if member.interim_proposal_id}
                  <a
                    class="lt-muted ban-note"
                    href="/patches/{slug}/governance/{member.interim_proposal_id}"
                    onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/${member.interim_proposal_id}`); }}
                  >while the members vote</a>
                {:else if member.banned_until}
                  <span class="lt-muted ban-note">until {formatDay(member.banned_until)}</span>
                {/if}
              </div>
              <div class="lt-item-actions member-actions">
                <ConfirmAction
                  label="Lift ban"
                  confirmLabel="Lift ban"
                  variant="default"
                  onConfirm={() => liftBan(member)}
                />
              </div>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
  </section>
{/if}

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

  .section-toggle {
    border: none;
    background: none;
    padding: 0;
    cursor: pointer;
    width: 100%;
    text-align: left;
  }

  .ban-note {
    font-size: 0.8rem;
  }

  .toggle-caret {
    font-size: 0.7rem;
    color: var(--color-text-muted);
    margin-left: 0.25rem;
  }
</style>
