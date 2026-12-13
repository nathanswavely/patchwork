<script>
  import { api } from '../lib/api.js';
  import PublicProfileNote from '../components/PublicProfileNote.svelte';
  import { login } from '../stores/auth.svelte.js';
  import { getQuery, navigate } from '../stores/router.svelte.js';
  import {
    prepareCreationOptions,
    serializeCreationResponse,
    passkeyErrorMessage,
  } from '../lib/webauthn.js';
  import { welcomePath } from '../lib/onboarding.js';
  import { isCreatorDestination, creatorFormPath, namedAfterPatch } from '../lib/creatorFlow.js';
  import CreatorPatchName from '../components/CreatorPatchName.svelte';
  import PersonNotPatchNote from '../components/PersonNotPatchNote.svelte';

  let query = $derived(getQuery());
  let token = $derived(query.get('token') || '');
  let redirectTo = $derived(query.get('redirect') || '');
  // Somebody on the way to make a patch (lib/creatorFlow.js) is asked its
  // name here and goes on to the form after the passkey choice.
  let creator = $derived(isCreatorDestination(redirectTo));
  let patchName = $state('');

  let validating = $state(true);
  let valid = $state(false);
  let validationError = $state('');
  let email = $state('');
  // Set when this signup is the one that claims the quilt (docs/adr/070).
  let needsBootstrapToken = $state(false);
  let bootstrapToken = $state('');

  let username = $state('');
  let displayName = $state('');
  let submitError = $state('');
  let submitting = $state(false);

  let registered = $state(false);
  let enrollingPasskey = $state(false);
  let passkeyError = $state('');
  let passkeyDone = $state(false);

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
    } else {
      validating = false;
      validationError = 'Missing signup token';
    }
  });

  async function validateToken() {
    validating = true;
    try {
      const data = await api(`auth/signup/${token}/validate`);
      email = data.email || '';
      needsBootstrapToken = data.needs_bootstrap_token === true;
      valid = true;
    } catch (e) {
      validationError = e.message || 'Invalid or expired signup link';
    } finally {
      validating = false;
    }
  }

  async function handleSubmit() {
    submitError = '';
    submitting = true;
    try {
      await api('auth/signup', {
        method: 'POST',
        body: {
          token,
          username: username.trim().toLowerCase(),
          display_name: displayName.trim() || undefined,
          bootstrap_token: needsBootstrapToken ? bootstrapToken.trim() : undefined,
        },
      });
      // Persist redirect so the post-login effect can apply it. Not for a
      // creator: that effect leaves this page the moment the session
      // exists, which is before the passkey choice below was ever shown.
      // This page takes them to the form itself, after it.
      if (creator) {
        localStorage.removeItem('patchwork_auth_redirect');
      } else if (redirectTo && redirectTo.startsWith('/')) {
        localStorage.setItem('patchwork_auth_redirect', redirectTo);
      }
      await login();
      registered = true;
    } catch (e) {
      submitError = e.message || 'Signup failed';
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
      if (!credential) throw new Error('Passkey setup was closed.');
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

  // The page sign-up was asked from rides through welcome (F-053).
  function goToDashboard() {
    navigate(creator ? creatorFormPath(patchName) : welcomePath(redirectTo));
  }
</script>

<div class="lt-fade-in">
  <div class="signup-page">
    {#if validating}
      <div class="state-block">
        <p class="lt-muted">Checking your link...</p>
      </div>
    {:else if !valid}
      <div class="state-block">
        <h1>Link expired</h1>
        <p class="lt-error-text">{validationError}</p>
        <p class="lt-muted" style="margin-top: 1rem;">
          No account was created yet. Request a new sign-in link and
          you'll be right back here.
        </p>
        <a href="/login" class="lt-btn lt-btn-primary" style="margin-top: 1rem;"
           onclick={(e) => { e.preventDefault(); navigate('/login'); }}>
          Request a new link
        </a>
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
        {:else}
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
          <button class="lt-btn lt-btn-secondary" style="margin-top: 0.5rem;" onclick={goToDashboard}>
            Skip for now
          </button>
        {/if}
      </div>
    {:else}
      <div class="state-block">
        {#if creator}
          <h1>Your patch, and you</h1>
          <p class="lt-muted" style="margin-bottom: 1.5rem;">
            You're signing up as <strong>{email}</strong>. This asks for two names: your patch's, and your own.
          </p>
        {:else}
          <h1>Choose your username</h1>
          <p class="lt-muted" style="margin-bottom: 1.5rem;">
            You're signing up as <strong>{email}</strong>. Pick a username for your profile. Choose wisely, it can't be changed.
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
            placeholder="e.g. maria-lopez"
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
            <p class="hint lt-muted">3-30 characters: lowercase letters, numbers, hyphens.{#if creator}{' '}It can't be changed later.{/if}</p>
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

          {#if needsBootstrapToken}
            <!-- Nobody has claimed this quilt yet, so this account becomes
                 its admin and the token is what proves you are the operator
                 rather than whoever found the address first (docs/adr/070). -->
            <label for="bootstrap-token">Bootstrap token <span class="required">*</span></label>
            <input
              class="lt-field"
              id="bootstrap-token"
              type="text"
              bind:value={bootstrapToken}
              autocapitalize="off"
              autocorrect="off"
              spellcheck="false"
              required
              disabled={submitting}
            />
            <p class="hint lt-muted">
              This account will run the quilt. The token is in the server's
              first-run log, unless it was set in configuration.
            </p>
          {/if}

          <button
            type="submit"
            class="lt-btn lt-btn-primary"
            disabled={submitting || !username.trim() || (needsBootstrapToken && !bootstrapToken.trim())}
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
  .signup-page {
    padding-top: 3rem;
    padding-bottom: 3rem;
  }

  .signup-page .state-block {
    max-width: 480px;
    margin: 0 auto;
  }

  .signup-page h1 {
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
