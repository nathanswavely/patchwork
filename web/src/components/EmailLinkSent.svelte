<script>
  /**
   * What follows asking for a sign-in link: "Check your email" with the
   * field for the code another device shows, or the refusal a closed quilt
   * gives an address with no account. Drawn from a `createEmailLink` flow
   * (lib/emailLink.svelte.js) by every page that has an email field, so the
   * round trip reads the same wherever it was started.
   */
  import { getInstanceName } from '../stores/quilt.svelte.js';

  let { flow } = $props();
  let instanceName = $derived(getInstanceName());
</script>

{#if flow.inviteRequired}
  <div class="sent-state">
    <h1>No account for this address</h1>
    <p>New accounts on {instanceName} are by invitation. To create one, open the invite link you were sent.</p>
    <button class="lt-btn-link" onclick={flow.reset}>
      Use a different email
    </button>
  </div>
{:else if flow.sent}
  <div class="sent-state">
    <h1>Check your email</h1>
    <p>We sent a sign-in link to <strong>{flow.email}</strong>.</p>
    <p class="lt-muted">It should arrive within a minute or two. Open the link to continue.</p>

    <form class="code-form" onsubmit={(e) => { e.preventDefault(); flow.verifyCode(); }}>
      <label for="signin-code">Opened the link on another device? Enter the code it shows</label>
      <input
        class="lt-field"
        id="signin-code"
        type="text"
        inputmode="numeric"
        autocomplete="one-time-code"
        pattern="[0-9 ]*"
        bind:value={flow.code}
        placeholder="123 456"
        required
        disabled={flow.codeLoading}
      />
      <button type="submit" class="lt-btn lt-btn-secondary submit-btn" disabled={flow.codeLoading || !flow.code.trim()}>
        {flow.codeLoading ? 'Checking...' : 'Continue'}
      </button>
    </form>
    {#if flow.codeError}
      <p class="lt-error-text">{flow.codeError}</p>
    {/if}

    <button class="lt-btn-link" onclick={flow.reset}>
      Use a different email
    </button>
  </div>
{/if}

<style>
  h1 {
    font-size: 1.6rem;
    font-weight: 700;
    margin-bottom: 0.4rem;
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

  .sent-state {
    padding: 2rem 0;
  }

  .sent-state p {
    font-size: 0.92rem;
    line-height: 1.5;
    margin-bottom: 0.5rem;
  }

  .code-form {
    margin: 1.25rem 0 1rem;
    max-width: 260px;
  }
</style>
