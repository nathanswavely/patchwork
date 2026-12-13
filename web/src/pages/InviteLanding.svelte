<script>
  import { api } from '../lib/api.js';
  import PublicProfileNote from '../components/PublicProfileNote.svelte';
  import { login } from '../stores/auth.svelte.js';
  import { getParams, getQuery, navigate } from '../stores/router.svelte.js';
  import { welcomePath } from '../lib/onboarding.js';
  import { inviteNext, isCreatorDestination, creatorFormPath, namedAfterPatch } from '../lib/creatorFlow.js';
  import CreatorPatchName from '../components/CreatorPatchName.svelte';
  import PersonNotPatchNote from '../components/PersonNotPatchNote.svelte';
  import { getEmailEnabled } from '../stores/quilt.svelte.js';
  import {
    prepareCreationOptions,
    serializeCreationResponse,
    passkeyErrorMessage,
    passkeysSupported,
  } from '../lib/webauthn.js';

  let token = $derived(getParams().token || '');
  // An invite may carry where its holder is headed (`?next=`, a same-origin
  // path or nothing). It is the admin's own link with a destination on the
  // end, so it changes where the page leads and never what the invite does.
  // When it is the creation form, the patch's name is asked here and the
  // form follows the way-back-in step (lib/creatorFlow.js).
  let next = $derived(inviteNext(getQuery()));
  let creator = $derived(isCreatorDestination(next));
  let patchName = $state('');
  let validating = $state(true);
  let valid = $state(false);
  let validationError = $state('');

  let username = $state('');
  let displayName = $state('');
  let email = $state('');
  let submitError = $state('');
  let submitting = $state(false);

  let registered = $state(false);
  let enrollingPasskey = $state(false);
  let passkeyError = $state('');
  let passkeyDone = $state(false);

  const canUsePasskeys = passkeysSupported();

  // An account must leave this page with at least one way back into it
  // (docs/adr/071). Where the quilt can send mail, the address collected
  // below is that way and the passkey is a convenience on top. Where it
  // cannot, recovery codes are the only floor available, so they are not
  // optional and there is no plain "skip".
  let emailIsFloor = $derived(getEmailEnabled());

  let recoveryCodes = $state(null);
  let recoveryError = $state('');
  let loadingRecovery = $state(false);
  let recoverySaved = $state(false);

  // True once this account has something that survives losing the session.
  let hasWayBackIn = $derived(emailIsFloor || passkeyDone || recoverySaved);

  // Chosen, not derived: same rules the server enforces (docs/adr/013).
  const USERNAME_PATTERN = '[a-z0-9][a-z0-9\\-]{1,28}[a-z0-9]';
  let usernameHint = $derived.by(() => {
    const u = username.trim().toLowerCase();
    if (!u) return '';
    if (u.length < 3) return 'At least 3 characters.';
    if (!new RegExp(`^${USERNAME_PATTERN}$`).test(u)) {
      return 'Lowercase letters, numbers, and hyphens only, starting and ending with a letter or number.';
    }
    return '';
  });

  $effect(() => {
    if (token) {
      validateToken();
    }
  });

  async function validateToken() {
    validating = true;
    try {
      await api(`auth/invite/${token}/validate`);
      valid = true;
    } catch (e) {
      validationError = e.message || 'Invalid or expired invite link';
    } finally {
      validating = false;
    }
  }

  async function handleSubmit() {
    submitError = '';
    submitting = true;
    try {
      await api('auth/invite', {
        method: 'POST',
        body: {
          token,
          username: username.trim().toLowerCase(),
          display_name: displayName.trim() || undefined,
          email: emailIsFloor ? email.trim() : undefined,
        },
      });
      await login();
      registered = true;
    } catch (e) {
      submitError = e.message || 'Registration failed';
    } finally {
      submitting = false;
    }
  }

  async function enrollPasskey() {
    passkeyError = '';
    enrollingPasskey = true;
    try {
      const beginData = await api('auth/webauthn/register/begin', {
        method: 'POST',
      });

      const credentialOptions = prepareCreationOptions(beginData);
      const credential = await navigator.credentials.create(credentialOptions);
      const serialized = serializeCreationResponse(credential);

      await api('auth/webauthn/register/finish', {
        method: 'POST',
        body: serialized,
      });

      passkeyDone = true;
    } catch (e) {
      passkeyError = passkeyErrorMessage(e, 'enroll');
    } finally {
      enrollingPasskey = false;
    }
  }

  async function generateRecoveryCodes() {
    recoveryError = '';
    loadingRecovery = true;
    try {
      const data = await api('auth/recovery-codes', { method: 'POST' });
      recoveryCodes = data.codes || [];
    } catch (e) {
      recoveryError = e.message || 'Could not generate recovery codes';
    } finally {
      loadingRecovery = false;
    }
  }

  function copyRecoveryCodes() {
    navigator.clipboard?.writeText(recoveryCodes.join('\n'));
  }

  function goToDashboard() {
    navigate(creator ? creatorFormPath(patchName) : welcomePath(next));
  }
</script>

<div class="lt-fade-in">
  <div class="invite-page">
    {#if validating}
      <div class="state-block">
        <p class="lt-muted">Checking your invite...</p>
      </div>
    {:else if !valid}
      <div class="state-block">
        <h1>This invite didn't work</h1>
        <p class="lt-error-text">{validationError}</p>
        <p class="lt-muted" style="margin-top: 1rem;">
          This invite link may have expired or already been used.
          Ask your community admin for a new one.
        </p>
      </div>
    {:else if registered}
      <div class="state-block">
        <h1>You're in</h1>
        {#if passkeyDone}
          <p class="lt-success-text">Passkey saved.</p>
          <p class="lt-muted" style="margin-top: 0.5rem;">
            This device can sign you in from now on.
          </p>
          <button class="lt-btn lt-btn-primary" style="margin-top: 1.5rem;" onclick={goToDashboard}>
            {#if creator}Continue to your patch{:else}Take a look around{/if}
          </button>
        {:else if recoveryCodes}
          <p>Write these down before you go.</p>
          <p class="lt-muted" style="margin-top: 0.5rem;">
            This quilt cannot send email, so these codes are the only way back
            into your account if you lose this device. Each one works once.
          </p>
          <ul class="recovery-codes">
            {#each recoveryCodes as code}
              <li>{code}</li>
            {/each}
          </ul>
          <button class="lt-btn lt-btn-secondary" style="margin-top: 0.75rem;" onclick={copyRecoveryCodes}>
            Copy codes
          </button>
          <label class="ack">
            <input type="checkbox" bind:checked={recoverySaved} />
            I have saved these somewhere safe
          </label>
          <button
            class="lt-btn lt-btn-primary"
            style="margin-top: 1rem;"
            onclick={goToDashboard}
            disabled={!recoverySaved}
          >
            {#if creator}Continue to your patch{:else}Take a look around{/if}
          </button>
        {:else}
          {#if canUsePasskeys}
            <p>Create a passkey and this device signs you in with one tap.</p>
            <p class="lt-muted" style="margin-top: 0.5rem;">
              The key stays on your device, and we never hold a password for you.
            </p>
            <button
              class="lt-btn lt-btn-primary"
              style="margin-top: 1rem;"
              onclick={enrollPasskey}
              disabled={enrollingPasskey}
            >
              {enrollingPasskey ? 'Waiting for your browser...' : 'Create a passkey'}
            </button>
            {#if passkeyError}
              <p class="lt-error-text">{passkeyError}</p>
            {/if}
          {:else}
            <p>This browser cannot create a passkey.</p>
          {/if}

          {#if hasWayBackIn}
            <button class="lt-btn lt-btn-secondary" style="margin-top: 0.5rem;" onclick={goToDashboard}>
              Skip for now
            </button>
            <p class="hint lt-muted" style="margin-top: 0.5rem;">
              You can sign in with an email link any time, and add a passkey
              later from Settings → Security.
            </p>
          {:else}
            <button
              class="lt-btn lt-btn-secondary"
              style="margin-top: 0.5rem;"
              onclick={generateRecoveryCodes}
              disabled={loadingRecovery}
            >
              {loadingRecovery ? 'Generating...' : 'Use recovery codes instead'}
            </button>
            {#if recoveryError}
              <p class="lt-error-text">{recoveryError}</p>
            {/if}
            <p class="hint lt-muted" style="margin-top: 0.5rem;">
              This quilt cannot send email, so a passkey or recovery codes are
              the only ways back into your account.
            </p>
          {/if}
        {/if}
      </div>
    {:else}
      <div class="state-block">
        <h1>You're invited</h1>
        {#if creator}
          <p class="lt-muted" style="margin-bottom: 1.5rem;">
            A patchwork user sent you this link to add your group. This asks for two names: your patch's, and your own.
          </p>
        {:else}
          <p class="lt-muted" style="margin-bottom: 1.5rem;">
            A patchwork user sent you this link. Pick a username to join.
          </p>
        {/if}

        <form onsubmit={(e) => { e.preventDefault(); handleSubmit(); }}>
          {#if creator}
            <CreatorPatchName bind:value={patchName} disabled={submitting} />
          {:else}
            <PersonNotPatchNote />
          {/if}
          <label for="username">Username <span class="required">*</span></label>
          <input
            class="lt-field"
            id="username"
            type="text"
            bind:value={username}
            placeholder="Choose a username"
            pattern={USERNAME_PATTERN}
            minlength="3"
            maxlength="30"
            autocapitalize="off"
            autocorrect="off"
            spellcheck="false"
            required
            disabled={submitting}
          />
          {#if usernameHint}
            <p class="hint">{usernameHint}</p>
          {:else}
            <p class="hint lt-muted">3-30 characters: lowercase letters, numbers, hyphens. This becomes your profile address and can't be changed later.</p>
          {/if}

          {#if creator && namedAfterPatch(patchName, username, '')}
            <p class="hint same-name" role="status">That's your patch's name. A username is yours, the person, and it can't be changed later.</p>
          {/if}

          <label for="display-name">Display Name</label>
          <input
            class="lt-field"
            id="display-name"
            type="text"
            bind:value={displayName}
            placeholder="How you'd like to be known (optional)"
            disabled={submitting}
          />
          <PublicProfileNote />
          {#if creator && namedAfterPatch(patchName, '', displayName)}
            <p class="hint same-name" role="status">That's your patch's name. This one is how you, the person, are shown.</p>
          {/if}

          {#if emailIsFloor}
            <label for="invite-email">Email <span class="required">*</span></label>
            <input
              class="lt-field"
              id="invite-email"
              type="email"
              bind:value={email}
              placeholder="you@example.com"
              autocapitalize="off"
              autocorrect="off"
              spellcheck="false"
              required
              disabled={submitting}
            />
            <p class="hint lt-muted">
              How you sign in if you ever lose your passkey. We send sign-in
              links to it and nothing else.
            </p>
          {/if}

          <button
            type="submit"
            class="lt-btn lt-btn-primary"
            disabled={submitting || !username.trim() || (emailIsFloor && !email.trim())}
          >
            {submitting ? 'Creating Account...' : 'Create Account'}
          </button>

          <p class="agree-line lt-muted">
            By creating an account you agree to the
            <a href="/terms" target="_blank" rel="noopener">User Agreement</a>
            and <a href="/privacy" target="_blank" rel="noopener">Privacy Policy</a>.
          </p>
        </form>

        {#if submitError}
          <p class="lt-error-text">{submitError}</p>
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .recovery-codes {
    list-style: none;
    margin: 1rem 0 0;
    padding: 0.75rem;
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(9rem, 1fr));
    gap: 0.35rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    font-family: var(--font-mono);
    font-size: 0.95rem;
    text-align: left;
  }

  .ack {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-top: 1rem;
    font-size: 0.9rem;
    text-align: left;
  }

  .ack input {
    width: auto;
    margin: 0;
  }

  .invite-page {
    padding-top: 3rem;
    padding-bottom: 3rem;
  }

  .invite-page .state-block {
    max-width: 480px;
    margin: 0 auto;
  }

  .invite-page h1 {
    margin-bottom: 0.5rem;
  }

  form {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  label {
    font-size: 0.85rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  .same-name {
    color: var(--color-text);
    margin-top: 0;
    padding: 0.5rem 0.75rem;
    border-left: 3px solid var(--color-primary);
    background: var(--color-surface, transparent);
    font-size: 0.85rem;
    line-height: 1.45;
  }

  .required {
    color: var(--color-error);
  }

  .hint {
    font-size: 0.78rem;
    color: var(--color-text-muted);
    margin-top: -0.4rem;
  }

  .agree-line {
    font-size: 0.78rem;
    margin: 0;
    text-align: center;
  }
  .agree-line a {
    color: inherit;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
</style>
