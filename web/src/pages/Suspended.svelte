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
      showToast('Sent', 'success');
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

  $effect(() => {
    stepUpStatus().then((s) => {
      canConfirm = !!s?.has_passkey || Number(s?.recovery_ready) > 0 || s?.active === true;
    });
  });

  async function addPasskey() {
    addingPasskey = true;
    try {
      const beginData = await api('auth/webauthn/register/begin', { method: 'POST' });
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

<div class="suspended lt-fade-in">
  <h1>This account is suspended</h1>
  <p>
    The people who run this quilt suspended it{#if suspension?.suspended_at}{' '}on {formatDay(suspension.suspended_at)}{/if}.
    While it is suspended you can't post, join, vote or read anything that isn't public.
    Public pages are still there for anyone signed out.
  </p>
  <p>You can still do these four things.</p>

  <section class="lt-section">
    <h2>Download your data</h2>
    <p>Everything this quilt holds about you, in one file.</p>
    <button class="lt-btn lt-btn-secondary" onclick={downloadMyData} disabled={downloading}>
      {downloading ? 'Preparing...' : 'Download my data'}
    </button>
  </section>

  <section class="lt-section">
    <h2>Ask them to look again</h2>
    {#if appeal}
      <div class="lt-card appeal">
        <p class="lt-muted">You wrote on {formatDay(appeal.created_at)}:</p>
        <p class="appeal-body">{appeal.body}</p>
        {#if waiting}
          <p class="lt-muted">It is waiting for an answer. You can write again once it has one.</p>
        {:else if appeal.reply}
          <p class="lt-muted">Their answer:</p>
          <p class="appeal-body">{appeal.reply}</p>
        {:else if appeal.status === 'handled'}
          <p class="lt-muted">They read it and marked it handled.</p>
        {:else}
          <p class="lt-muted">They closed it without an answer.</p>
        {/if}
      </div>
    {/if}
    {#if !waiting}
      <p>Say what you think they should know. It goes to the people who run this quilt and nobody else.</p>
      <label class="lt-label">
        <span>Your message</span>
        <textarea class="lt-field" rows="5" maxlength="4000" bind:value={appealText}></textarea>
      </label>
      <button class="lt-btn lt-btn-primary" onclick={sendAppeal} disabled={sending || !appealText.trim()}>
        {sending ? 'Sending...' : 'Send'}
      </button>
    {/if}
  </section>

  <section class="lt-section">
    <h2>Delete your account</h2>
    <p>
      This happens immediately and cannot be undone. Your details are erased and what you
      took part in stays, read as &ldquo;Deleted account&rdquo;.
    </p>
    {#if !canConfirm}
      <p class="lt-banner lt-tone-warning">
        Deleting asks you to confirm with a passkey, and this account has none yet.
        <button class="lt-btn lt-btn-sm lt-btn-secondary" onclick={addPasskey} disabled={addingPasskey}>
          {addingPasskey ? 'Adding...' : 'Add a passkey'}
        </button>
      </p>
    {/if}
    {#if blockingPatches.length > 0}
      <p role="status">
        You are the only admin of {blockingPatches.map((p) => p.name).join(', ')}.
        A patch can't be left without an admin, so ask in your message above for it to be handed on.
      </p>
    {/if}
    {#if user}
      <label class="lt-label">
        <span>Type your username to confirm: <strong>{user.username}</strong></span>
        <input class="lt-field" type="text" bind:value={confirmUsername} autocomplete="off" spellcheck="false" />
      </label>
      <button class="lt-btn lt-btn-danger" onclick={deleteAccount} disabled={deleting || confirmUsername !== user.username}>
        {deleting ? 'Deleting...' : 'Delete my account'}
      </button>
    {/if}
  </section>

  <section class="lt-section">
    <h2>Sign out</h2>
    <button class="lt-btn lt-btn-secondary" onclick={signOut}>Sign out</button>
  </section>

  <p class="lt-muted legal">
    <a href="/terms">Terms</a> · <a href="/privacy">Privacy</a>
  </p>
</div>

<style>
  .suspended {
    max-width: 40rem;
    margin: 0 auto;
    padding: 2rem 1rem;
  }

  .appeal {
    margin-bottom: 1rem;
  }

  .appeal-body {
    white-space: pre-wrap;
  }

  .legal {
    margin-top: 2rem;
  }
</style>
