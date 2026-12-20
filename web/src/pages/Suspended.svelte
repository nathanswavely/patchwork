<script>
  /**
   * The one page a suspended account signs in to
   * (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md).
   * It says what happened and offers four things: download your data, ask
   * the people who run the quilt to look again, delete the account, sign
   * out. The server lets this session reach those and nothing else
   * (middleware.SuspendedMayReach), so this page calls nothing beyond them.
   */
  import { api } from '../lib/api.js';
  import { formatDay } from '../lib/datetime.js';
  import { getUser, logout } from '../stores/auth.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { withStepUp, stepUpStatus, PasskeyRequiredError } from '../lib/stepUp.js';
  import { prepareCreationOptions, serializeCreationResponse, passkeyErrorMessage } from '../lib/webauthn.js';

  let user = $derived(getUser());
  let suspension = $state(null);
  let appealText = $state('');
  let sending = $state(false);

  $effect(() => {
    api('users/me/suspension').then((s) => { suspension = s; }).catch(() => { suspension = {}; });
  });

  let appeal = $derived(suspension?.appeal || null);
  let waiting = $derived(appeal?.status === 'pending');

  async function sendAppeal() {
    sending = true;
    try {
      const sent = await api('users/me/suspension/appeal', { method: 'POST', body: { body: appealText } });
      suspension = { ...suspension, appeal: sent };
      appealText = '';
    } catch (e) {
      showToast(e.message || 'Could not send it. Try again.', 'error');
    }
    sending = false;
  }

  // The personal export (docs/adr/012), fetched as AccountSettings does.
  let downloading = $state(false);
  async function downloadMyData() {
    downloading = true;
    try {
      const res = await fetch('/api/v1/users/me/export', { credentials: 'same-origin' });
      if (!res.ok) {
        const body = await res.json().catch(() => null);
        throw new Error(body?.error || `Download failed (${res.status})`);
      }
      const disposition = res.headers.get('Content-Disposition') || '';
      const named = disposition.match(/filename="?([^";]+)"?/);
      const url = URL.createObjectURL(await res.blob());
      const a = document.createElement('a');
      a.href = url;
      a.download = named ? named[1] : 'patchwork-my-data.json';
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      showToast(e.message || 'Download failed', 'error');
    }
    downloading = false;
  }

  // Deleting the account (docs/adr/086) takes the step-up it always takes.
  // Adding a passkey is reachable here so that step-up can be given.
  let canConfirm = $state(true);
  let addingPasskey = $state(false);
  let confirmUsername = $state('');
  let deleting = $state(false);
  let blockingPatches = $state([]);
  let deleteOpen = $state(false);

  $effect(() => {
    stepUpStatus().then((s) => {
      canConfirm = !!s?.has_passkey || Number(s?.recovery_ready) > 0 || s?.active === true;
    });
  });

  async function addPasskey() {
    addingPasskey = true;
    try {
      const beginData = await withStepUp(() => api('auth/webauthn/register/begin', { method: 'POST' }));
      const credential = await navigator.credentials.create(prepareCreationOptions(beginData));
      if (!credential) throw new Error('Passkey setup was closed.');
      await api('auth/webauthn/register/finish', {
        method: 'POST',
        body: { ...serializeCreationResponse(credential), name: 'Passkey' },
      });
      canConfirm = true;
      showToast('Passkey added', 'success');
    } catch (e) {
      showToast(passkeyErrorMessage(e, 'enroll'), 'error');
    }
    addingPasskey = false;
  }

  async function deleteAccount() {
    deleting = true;
    try {
      await withStepUp(() => api('users/me', { method: 'DELETE', body: { confirm_username: confirmUsername } }));
      localStorage.clear();
      window.location.href = '/';
    } catch (e) {
      if (e instanceof PasskeyRequiredError) canConfirm = false;
      blockingPatches = e?.data?.patches || [];
      showToast(e.message || 'Failed to delete account', 'error');
      deleting = false;
    }
  }

  async function signOut() {
    await logout();
    window.location.href = '/';
  }
</script>

<div class="lt-fade-in suspended-page">
  <h1>Your account is suspended</h1>
  <p class="subtitle">
    {#if suspension?.suspended_at}Since {formatDay(suspension.suspended_at)}.{' '}{/if}You can't post or see
    members-only pages until it's lifted.
  </p>

  {#if waiting}
    <p class="status">Your appeal is with the stewards. You'll see their reply here.</p>
  {:else}
    {#if appeal}
      <div class="reply">
        <span class="label">The stewards replied</span>
        <p>{appeal.reply || 'They read your appeal and closed it.'}</p>
      </div>
    {/if}
    <form onsubmit={(e) => { e.preventDefault(); sendAppeal(); }}>
      <label for="appeal">{appeal ? 'Write again' : 'Ask the stewards to reconsider'}</label>
      <textarea class="lt-field" id="appeal" rows="4" maxlength="4000" bind:value={appealText}></textarea>
      <button type="submit" class="lt-btn lt-btn-primary" disabled={sending || !appealText.trim()}>
        {sending ? 'Sending...' : 'Send'}
      </button>
    </form>
  {/if}

  <div class="actions">
    <button class="lt-btn-link" onclick={downloadMyData} disabled={downloading}>
      {downloading ? 'Preparing...' : 'Download my data'}
    </button>
    <button class="lt-btn-link" onclick={() => (deleteOpen = !deleteOpen)}>Delete account</button>
    <button class="lt-btn-link" onclick={signOut}>Sign out</button>
  </div>

  {#if deleteOpen && user}
    <div class="delete">
      {#if !canConfirm}
        <p>
          Deleting needs a passkey to confirm.
          <button class="lt-btn-link" onclick={addPasskey} disabled={addingPasskey}>
            {addingPasskey ? 'Adding...' : 'Add one'}
          </button>
        </p>
      {/if}
      {#if blockingPatches.length > 0}
        <p role="status">You're the only admin of {blockingPatches.map((p) => p.name).join(', ')}. Ask the stewards to hand it on first.</p>
      {/if}
      <label for="confirm-username">This can't be undone. Type <strong>{user.username}</strong> to confirm.</label>
      <input class="lt-field" id="confirm-username" type="text" bind:value={confirmUsername} autocomplete="off" spellcheck="false" />
      <button class="lt-btn lt-btn-danger" onclick={deleteAccount} disabled={deleting || confirmUsername !== user.username}>
        {deleting ? 'Deleting...' : 'Delete my account'}
      </button>
    </div>
  {/if}
</div>

<style>
  .suspended-page {
    max-width: 440px;
    padding-top: 4rem;
    padding-bottom: 3rem;
  }

  h1 {
    font-size: 1.6rem;
    font-weight: 700;
    margin-bottom: 0.4rem;
  }

  .subtitle,
  .status {
    font-size: 0.92rem;
    color: var(--color-text-muted);
    line-height: 1.5;
  }

  .subtitle {
    margin-bottom: 2rem;
  }

  form,
  .delete {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  label,
  .label {
    font-size: 0.82rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  .reply {
    margin-bottom: 1.5rem;
    padding-left: 0.75rem;
    border-left: 2px solid var(--color-border);
  }

  .reply p {
    margin-top: 0.25rem;
    font-size: 0.92rem;
    line-height: 1.5;
    white-space: pre-wrap;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 1.25rem;
    margin-top: 2rem;
    padding-top: 1.5rem;
    border-top: 1px solid var(--color-border);
    font-size: 0.88rem;
  }

  .delete {
    margin-top: 1.25rem;
    font-size: 0.88rem;
  }

  .delete p {
    line-height: 1.5;
  }
</style>
