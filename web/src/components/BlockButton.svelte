<script>
  /**
   * Block affordance: a person stops reading another person's words on
   * noticeboards and under proposals (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md).
   * It sits beside Report, in the same weight, and asks first in a sheet that
   * says what a block does and does not do. Renders nothing for signed-out
   * visitors, for the signed-in person's own content, or with no id yet.
   *
   * The sheet can also open the report dialog for the same person, off by
   * default. That dialog is ReportButton's own, opened headless, so there is
   * one report form.
   */
  import { Prohibit } from 'phosphor-svelte';
  import Modal from './Modal.svelte';
  import ReportButton from './ReportButton.svelte';
  import { api } from '../lib/api.js';
  import { isLoggedIn, getUser } from '../stores/auth.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';

  let {
    userId = '',
    name = '',
    // Called after the block is made, so the page can reload and let the
    // server send the hidden rows back as placeholders.
    onBlocked = () => {},
  } = $props();

  let open = $state(false);
  let alsoReport = $state(false);
  let reportOpen = $state(false);
  let submitting = $state(false);

  let isSelf = $derived(!!userId && getUser()?.id === userId);

  async function block() {
    if (submitting) return;
    submitting = true;
    try {
      await api(`users/me/blocked/${encodeURIComponent(userId)}`, { method: 'PUT' });
      const report = alsoReport;
      open = false;
      alsoReport = false;
      showToast(`You blocked ${name}.`, 'success');
      onBlocked();
      if (report) reportOpen = true;
    } catch (e) {
      showToast(e.message || 'Could not block', 'error');
    } finally {
      submitting = false;
    }
  }
</script>

{#if isLoggedIn() && userId && !isSelf}
  <button class="block-trigger" onclick={() => { alsoReport = false; open = true; }}>
    <Prohibit size={13} weight="duotone" />
    <span>Block {name}</span>
  </button>

  <Modal {open} label="Block {name}?" onClose={() => { open = false; }}>
    <h2 class="block-title">Block {name}?</h2>
    <p class="block-copy">
      You won't see what {name} writes on noticeboards or under proposals, and it won't reach your notifications. {name} won't see your contact card. {name} isn't told.
    </p>
    <p class="block-copy">
      Proposals, votes and elections still show in full. If you share a patch, {name} is still in it: leaving the patch is how you stop sharing a room.
    </p>

    <label class="lt-check block-report">
      <input type="checkbox" bind:checked={alsoReport} disabled={submitting} />
      <span>Also report {name} to this quilt's stewards</span>
    </label>

    <div class="block-actions">
      <button class="lt-btn lt-btn-secondary" onclick={() => { open = false; }} disabled={submitting}>Cancel</button>
      <button class="lt-btn lt-btn-danger" onclick={block} disabled={submitting}>
        {submitting ? 'Blocking…' : 'Block'}
      </button>
    </div>
  </Modal>

  <ReportButton variant="headless" entityType="user" entityId={userId} entityName={name} bind:open={reportOpen} />
{/if}

<style>
  .block-trigger {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.25rem 0.5rem;
    border: none;
    background: none;
    color: var(--color-text-muted);
    font-size: 0.8rem;
    font-weight: 500;
    cursor: pointer;
    border-radius: var(--radius);
    transition: color 100ms ease, background 100ms ease;
  }

  .block-trigger:hover {
    color: var(--color-text);
    background: var(--color-overlay);
  }

  .block-title {
    font-size: 1.15rem;
    font-weight: 700;
    margin-bottom: 0.6rem;
    padding-right: 1.5rem;
  }

  .block-copy {
    font-size: 0.88rem;
    line-height: 1.5;
    margin-bottom: 0.75rem;
  }

  .block-report {
    gap: 0.6rem;
    align-items: flex-start;
    font-size: 0.88rem;
    margin: 1rem 0;
  }

  .block-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
</style>
