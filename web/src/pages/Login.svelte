<script>
  import { api } from '../lib/api.js';
  import { createEmailLink } from '../lib/emailLink.svelte.js';
  import EmailLinkSent from '../components/EmailLinkSent.svelte';
  import { login } from '../stores/auth.svelte.js';
  import { navigate, getQuery, isSafeRedirectPath } from '../stores/router.svelte.js';
  import { getInstanceName, getInviteOnly } from '../stores/quilt.svelte.js';
  import {
    prepareRequestOptions,
    serializeAssertionResponse,
    passkeyErrorMessage,
    passkeysSupported,
  } from '../lib/webauthn.js';

  let instanceName = $derived(getInstanceName());
  // A quilt that takes new accounts by invitation only (docs/adr/2026-12-04-
  // a-quilt-can-take-new-accounts-by-invitation-only.md) opens on sign-in and
  // says so before anybody types an address.
  let inviteOnly = $derived(getInviteOnly());

  // Read once, not derived: WebAuthn availability is a property of the
  // browser, and cannot change while the page is open.
  const canUsePasskeys = passkeysSupported();

  // Support redirect after auth and owner-specific context. Only accept a
  // same-origin relative path — anything else falls back to '/' rather
  // than sending the user off-site (open-redirect guard).
  let query = $derived(getQuery());
  let requestedRedirect = $derived(query.get('redirect'));
  let redirectTo = $derived(isSafeRedirectPath(requestedRedirect) ? requestedRedirect : '/');
  let isOwnerContext = $derived(query.get('context') === 'owner');

  // The email round trip, shared with the page somebody is sent to make a
  // patch: the request, the sent state and the code are lib/emailLink's.
  const flow = createEmailLink(() => redirectTo);

  let passKeyError = $state('');
  let passKeyLoading = $state(false);

  // The global bar's Log In affordance (docs/adr/040) sends people here
  // with ?mode=signin so the sign-in panel opens directly, instead of
  // landing on the signup-primary panel and making them click through.
  let showSignIn = $state(getQuery().get('mode') === 'signin');
  let showRecovery = $state(false);
  let recoveryUsername = $state('');
  let recoveryCode = $state('');
  let recoveryError = $state('');
  let recoveryLoading = $state(false);

  async function handleRecoveryLogin() {
    recoveryError = '';
    recoveryLoading = true;
    try {
      await api('auth/recovery', {
        method: 'POST',
        body: { username: recoveryUsername, code: recoveryCode },
      });
      await login();
      // Land on security settings: the next moves are enrolling a
      // replacement passkey and checking how many codes are left.
      navigate('/settings/security');
    } catch (e) {
      recoveryError = e.message || 'Recovery failed';
    } finally {
      recoveryLoading = false;
    }
  }

  async function handlePasskeyLogin() {
    passKeyError = '';
    passKeyLoading = true;
    try {
      const beginData = await api('auth/webauthn/login/begin', {
        method: 'POST',
      });
      const credentialOptions = prepareRequestOptions(beginData);
      const credential = await navigator.credentials.get(credentialOptions);
      if (!credential) throw new Error('Passkey prompt was closed.');
      const serialized = serializeAssertionResponse(credential);
      await api('auth/webauthn/login/finish', {
        method: 'POST',
        body: serialized,
      });
      await login();
      navigate(redirectTo);
    } catch (e) {
      passKeyError = passkeyErrorMessage(e, 'login');
    } finally {
      passKeyLoading = false;
    }
  }
</script>

<div class="lt-fade-in">
  <div class="login-page">

    {#if flow.past}
      <EmailLinkSent {flow} />

    {:else if !showSignIn && !inviteOnly}
      <!-- Primary: Sign up / Join -->
      {#if isOwnerContext}
        <h1>Create your account</h1>
        <p class="subtitle">Set up your account to claim and manage your patch on {instanceName}.</p>
      {:else}
        <h1>Join {instanceName}</h1>
        <p class="subtitle">Enter your email and we'll send you a sign-in link. No password needed.</p>
      {/if}

      <form onsubmit={(e) => { e.preventDefault(); flow.request(); }}>
        <label for="email">Email address</label>
        <input
          class="lt-field"
          id="email"
          type="email"
          bind:value={flow.email}
          placeholder="you@example.com"
          required
          disabled={flow.loading}
        />
        <button type="submit" class="lt-btn lt-btn-primary submit-btn" disabled={flow.loading || !flow.email.trim()}>
          {flow.loading ? 'Sending...' : 'Continue with email'}
        </button>
      </form>
      {#if flow.error}
        <p class="lt-error-text">{flow.error}</p>
      {/if}

      <div class="signin-link">
        <span class="lt-muted">Already have an account?</span>
        <button class="lt-btn-link" onclick={() => showSignIn = true}>Sign in</button>
      </div>

    {:else}
      <!-- Secondary: Returning user sign-in -->
      <h1>Welcome back</h1>
      <p class="subtitle">Sign in to {instanceName}.</p>

      <div class="signin-options">
        <div class="signin-option">
          <h2>Passkey</h2>
          {#if !canUsePasskeys}
            <p class="lt-muted">
              This browser cannot use passkeys. Sign in with an email link below.
            </p>
          {:else}
            <p class="lt-muted">The quickest way in. Your key stays on your device.</p>
            <button
              class="lt-btn lt-btn-primary passkey-btn"
              onclick={handlePasskeyLogin}
              disabled={passKeyLoading}
            >
              {passKeyLoading ? 'Authenticating...' : 'Sign in with passkey'}
            </button>
            {#if passKeyError}
              <p class="lt-error-text">{passKeyError}</p>
            {/if}
          {/if}
        </div>

        <div class="divider">
          <span>or</span>
        </div>

        <div class="signin-option">
          <h2>Email</h2>
          <p class="lt-muted">On a device without your passkey? We'll send you a sign-in link.</p>
          <form onsubmit={(e) => { e.preventDefault(); flow.request(); }}>
            <input
              class="lt-field"
              type="email"
              bind:value={flow.email}
              placeholder="you@example.com"
              required
              disabled={flow.loading}
            />
            <button type="submit" class="lt-btn lt-btn-secondary submit-btn" disabled={flow.loading || !flow.email.trim()}>
              {flow.loading ? 'Sending...' : 'Send sign-in link'}
            </button>
          </form>
          {#if flow.error}
            <p class="lt-error-text">{flow.error}</p>
          {/if}
        </div>
      </div>

      {#if showRecovery}
        <div class="recovery-option">
          <h2>Recovery code</h2>
          <p class="lt-muted">
            Enter your username and one of your saved recovery codes. Each
            code works once.
          </p>
          <form onsubmit={(e) => { e.preventDefault(); handleRecoveryLogin(); }}>
            <input
              class="lt-field"
              type="text"
              bind:value={recoveryUsername}
              placeholder="username"
              autocapitalize="none"
              autocorrect="off"
              required
              disabled={recoveryLoading}
            />
            <input
              class="lt-field"
              type="text"
              bind:value={recoveryCode}
              placeholder="xxxx-xxxx-xxxx"
              autocapitalize="none"
              autocorrect="off"
              required
              disabled={recoveryLoading}
            />
            <button
              type="submit"
              class="lt-btn lt-btn-secondary submit-btn"
              disabled={recoveryLoading || !recoveryUsername.trim() || !recoveryCode.trim()}
            >
              {recoveryLoading ? 'Checking...' : 'Sign in with recovery code'}
            </button>
          </form>
          {#if recoveryError}
            <p class="lt-error-text">{recoveryError}</p>
          {/if}
        </div>
      {:else}
        <div class="recovery-link">
          <button class="lt-btn-link muted-link" onclick={() => showRecovery = true}>
            Lost your passkey? Use a recovery code
          </button>
        </div>
      {/if}

      {#if inviteOnly}
        <p class="signin-link lt-muted invite-only-note">
          New accounts on {instanceName} are by invitation. To create one, open the invite link you were sent.
        </p>
      {:else}
        <div class="signin-link">
          <span class="lt-muted">New here?</span>
          <button class="lt-btn-link" onclick={() => showSignIn = false}>Create an account</button>
        </div>
      {/if}
    {/if}

  </div>
</div>

<style>
  .login-page {
    padding-top: 4rem;
    padding-bottom: 3rem;
  }

  h1 {
    font-size: 1.6rem;
    font-weight: 700;
    margin-bottom: 0.4rem;
  }

  .subtitle {
    font-size: 0.92rem;
    color: var(--color-text-muted);
    line-height: 1.5;
    margin-bottom: 2rem;
    max-width: 380px;
  }

  form {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  label {
    font-size: 0.82rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  .submit-btn {
    margin-top: 0.25rem;
  }

  .signin-link {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin-top: 2rem;
    padding-top: 1.5rem;
    border-top: 1px solid var(--color-border);
    font-size: 0.88rem;
  }

  .invite-only-note {
    display: block;
    line-height: 1.5;
  }

  /* Sign-in options */
  .signin-options {
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
  }

  .signin-option h2 {
    font-size: 1rem;
    font-weight: 600;
    margin-bottom: 0.3rem;
  }

  .signin-option .lt-muted {
    font-size: 0.85rem;
    margin-bottom: 0.75rem;
  }

  .divider {
    display: flex;
    align-items: center;
    gap: 1rem;
    color: var(--color-text-muted);
    font-size: 0.8rem;
  }

  .divider::before,
  .divider::after {
    content: '';
    flex: 1;
    height: 1px;
    background: var(--color-border);
  }

  .passkey-btn {
    width: 100%;
    justify-content: center;
  }

  .recovery-link {
    margin-top: 1.25rem;
  }

  .muted-link {
    color: var(--color-text-muted);
    font-size: 0.82rem;
    font-weight: 400;
  }

  .recovery-option {
    margin-top: 1.5rem;
    padding-top: 1.5rem;
    border-top: 1px solid var(--color-border);
  }

  .recovery-option h2 {
    font-size: 1rem;
    font-weight: 600;
    margin-bottom: 0.3rem;
  }

  .recovery-option .lt-muted {
    font-size: 0.85rem;
    margin-bottom: 0.75rem;
  }

  @media (max-width: 640px) {
    .submit-btn,
    .passkey-btn {
      min-height: 44px;
    }
  }
</style>
