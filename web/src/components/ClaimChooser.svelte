<script>
  import { tick } from 'svelte';
  import { claimStart } from '../lib/claimStart.js';

  /**
   * ClaimChooser: the form a new claim is made on. It shows one form at
   * a time and opens on the one `claimStart` names: email where a link
   * can be sent, otherwise asking the quilt admins. The other forms are
   * links under it, and the methods for somebody who runs the website
   * sit behind the last of them.
   *
   * It sends nothing itself: `onsubmit` gets the body for
   * POST /api/v1/nodes/{slug}/claim. What was typed survives a failed
   * submit and a switch between forms.
   */
  let { methods, verificationDomain = '', claiming = false, error = '', onsubmit } = $props();

  let plan = $derived(claimStart(methods));
  // null until the person switches, so the form follows the methods map
  // when it arrives after the first render.
  let chosen = $state(null);
  let form = $derived(chosen && plan.forms.includes(chosen) ? chosen : plan.start);

  let email = $state('');
  let evidence = $state('');
  let technical = $state('');

  // A submit's error belongs to the form that was sent, and switching
  // away hides it. Before any submit the error is the page's own.
  let sentFrom = $state(null);

  let root;
  async function show(next) {
    chosen = next;
    await tick();
    root?.querySelector('input, textarea')?.focus();
  }
  // Named, so each link's words sit in plain markup.
  const toEmail = () => show('email');
  const toAdmin = () => show('admin');
  const toTechnical = () => show('technical');

  let disabled = $derived(
    claiming
    || (form === 'email' && !email.includes('@'))
    || (form === 'technical' && !technical)
  );

  function submit(e) {
    e.preventDefault();
    if (disabled) return;
    sentFrom = form;
    if (form === 'email') onsubmit({ method: 'email', email: email.trim() });
    else if (form === 'admin') onsubmit({ method: 'admin', evidence: evidence.trim() });
    else onsubmit({ method: technical });
  }
</script>

<form class="claim-chooser" onsubmit={submit} bind:this={root}>
  {#if form === 'email'}
    <div class="field">
      <label class="lt-label" for="claim-email">Your email at {verificationDomain}</label>
      <input class="lt-field" id="claim-email" type="email" autocomplete="email" bind:value={email} placeholder={'you@' + verificationDomain} />
    </div>
  {:else if form === 'admin'}
    <div class="field">
      <label class="lt-label" for="claim-evidence">How are you connected?</label>
      <textarea class="lt-field" id="claim-evidence" bind:value={evidence} rows="3" placeholder="I run the venue."></textarea>
    </div>
  {:else}
    <fieldset class="methods">
      <legend class="lt-sr-only">Verify with the website</legend>
      {#if plan.technical.includes('dns')}
        <label class="method-card" class:selected={technical === 'dns'}>
          <input type="radio" name="claim-technical" value="dns" bind:group={technical} />
          <span><strong>DNS record</strong><span class="lt-muted">Add a TXT record to {verificationDomain}.</span></span>
        </label>
      {/if}
      {#if plan.technical.includes('meta_tag')}
        <label class="method-card" class:selected={technical === 'meta_tag'}>
          <input type="radio" name="claim-technical" value="meta_tag" bind:group={technical} />
          <span><strong>Meta tag</strong><span class="lt-muted">Add a tag to the homepage.</span></span>
        </label>
      {/if}
      {#if plan.technical.includes('did')}
        <label class="method-card" class:selected={technical === 'did'}>
          <input type="radio" name="claim-technical" value="did" bind:group={technical} />
          <span><strong>atproto handle</strong><span class="lt-muted">Use the did:web identity on {verificationDomain}.</span></span>
        </label>
      {/if}
    </fieldset>
  {/if}

  {#if error && (sentFrom === null || sentFrom === form)}
    <p class="lt-error-text" role="alert">{error}</p>
  {/if}

  <div class="lt-actions">
    <button class="lt-btn lt-btn-primary" type="submit" {disabled}>
      {#if claiming}Sending…{:else if form === 'email'}Send link{:else if form === 'admin'}Send for review{:else}Continue{/if}
    </button>
  </div>

  <div class="other-ways">
    {#if form !== 'email' && plan.forms.includes('email')}
      <button class="lt-btn-link other-way" type="button" onclick={toEmail}>Have an address at {verificationDomain}? Use email.</button>
    {/if}
    {#if form === 'email'}
      <button class="lt-btn-link other-way" type="button" onclick={toAdmin}>No address there? Ask the quilt admins.</button>
    {:else if form === 'technical'}
      <button class="lt-btn-link other-way" type="button" onclick={toAdmin}>Ask the quilt admins.</button>
    {/if}
    {#if form !== 'technical' && plan.forms.includes('technical')}
      <button class="lt-btn-link other-way" type="button" onclick={toTechnical}>Run the website? Verify with it.</button>
    {/if}
  </div>
</form>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    margin-bottom: 1rem;
  }

  .methods {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin: 0 0 1rem;
    padding: 0;
    border: 0;
    min-width: 0;
  }

  .method-card {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: border-color 150ms ease, background 150ms ease;
  }

  .method-card:hover,
  .method-card.selected {
    border-color: var(--color-primary);
  }

  .method-card.selected {
    background: color-mix(in srgb, var(--color-primary) 5%, var(--color-surface));
  }

  .method-card:focus-within {
    outline: 2px solid var(--color-primary);
    outline-offset: 2px;
  }

  .method-card input[type="radio"] {
    margin: 0;
    flex-shrink: 0;
  }

  .method-card > span {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .method-card strong {
    font-size: 0.9rem;
  }

  .method-card .lt-muted {
    font-size: 0.78rem;
  }

  .lt-error-text {
    margin: -0.25rem 0 0.75rem;
  }

  .other-ways {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.5rem;
    margin-top: 1.25rem;
  }

  .other-way {
    font-size: 0.82rem;
    color: var(--color-text-muted);
    text-decoration: underline;
    text-align: left;
    overflow-wrap: anywhere;
  }
</style>
