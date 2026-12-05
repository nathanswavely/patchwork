<script>
  /**
   * "Know who runs this? Send them a link." — the visitor's half of
   * docs/adr/2026-12-05-anyone-can-tell-the-owner.md. Patchwork sends
   * nothing: the visitor copies a link and a message and sends it from
   * their own phone, the way an intro on a social link is copied out
   * (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md). The
   * quilt's domain never writes to a stranger because a visitor asked it to.
   *
   * The link is the same for everybody and records nothing: no token, no
   * inviter, no count. It proves nothing either, so it leads to the
   * ordinary claim.
   */
  import Modal from './Modal.svelte';
  import { showToast } from '../stores/toast.svelte.js';
  import { getInstanceName } from '../stores/quilt.svelte.js';

  let { open = false, onClose = () => {}, slug, patchName } = $props();

  let instanceName = $derived(getInstanceName());
  let link = $derived(`${window.location.origin}/patches/${slug}/yours`);

  // Seeded once per opening and then the visitor's: they know the person
  // and the register better than a template does.
  let message = $state('');
  let seededFor = '';
  $effect(() => {
    const key = open ? `${slug}|${link}` : '';
    if (key && key !== seededFor) {
      seededFor = key;
      message = `Hi! ${patchName} has a page on ${instanceName}, a shared calendar and map of what's going on around here. Someone in the community made it, and nobody runs it yet. If it's yours, you can claim it here: ${link}`;
    }
    if (!open) seededFor = '';
  });

  const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function';

  async function copy(text, what) {
    try {
      await navigator.clipboard.writeText(text);
      showToast(`${what} copied`);
    } catch {
      showToast("Copy didn't work. Select the text and copy it by hand.", 'error');
    }
  }

  async function share() {
    try {
      await navigator.share({ text: message });
    } catch {
      // Dismissing the share sheet rejects too; neither is worth a toast.
    }
  }
</script>

<Modal {open} {onClose} label="Send {patchName} to whoever runs it">
  <div class="tell-owner">
    <h2>Know who runs {patchName}?</h2>
    <p class="lt-muted">
      Send them this link, by text, DM or email. It shows them the page and
      how to claim it. {instanceName} won't message anyone for you, and the
      link doesn't let anyone claim the page without showing it's theirs.
    </p>

    <label class="lt-label" for="tell-owner-message">Message</label>
    <textarea
      id="tell-owner-message"
      class="lt-field"
      rows="5"
      bind:value={message}
    ></textarea>

    <div class="tell-owner-actions">
      <button class="lt-btn lt-btn-primary" onclick={() => copy(message, 'Message')}>Copy message</button>
      <button class="lt-btn lt-btn-secondary" onclick={() => copy(link, 'Link')}>Copy link only</button>
      {#if canShare}
        <button class="lt-btn lt-btn-ghost" onclick={share}>Share…</button>
      {/if}
    </div>
  </div>
</Modal>

<style>
  .tell-owner h2 {
    margin: 0 0 0.5rem;
    font-size: 1.15rem;
  }

  .tell-owner p {
    margin: 0 0 1rem;
    line-height: 1.5;
  }

  .tell-owner textarea {
    width: 100%;
    resize: vertical;
  }

  .tell-owner-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.75rem;
  }
</style>
