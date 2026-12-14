<script>
  /**
   * The page somebody is sent to make a patch of their own
   * (docs/adr/2026-12-13-someone-can-be-sent-a-link-to-make-a-patch.md).
   * Written to a person who runs a group and has probably never seen this
   * quilt: it says what they are being asked to do, shows the quilt they
   * would be joining, and starts them toward the ordinary creation form.
   *
   * A doorway, not an explanation. docs/adr/068 keeps the explaining to the
   * About page and /governance, so this page carries one sentence of
   * orientation (Welcome's own) and links to About for the rest. It lists
   * no features and must not start to.
   *
   * The link is the same for everybody and carries nothing: no token, no
   * inviter, no count. So it grants nothing either. The account is made by
   * the emailed link, as on the sign-in page (the address is asked for here
   * to save the hop, through the same lib/emailLink). A quilt that takes
   * new accounts by invitation, or cannot send mail, makes none from this
   * page: it says so and offers sign-in.
   */
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import {
    getInstanceName, getInstanceStats, isInstanceLoaded, getInviteOnly, getEmailEnabled,
  } from '../stores/quilt.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { createEmailLink } from '../lib/emailLink.svelte.js';
  import { CREATOR_DESTINATION } from '../lib/creatorFlow.js';
  import EmailLinkSent from '../components/EmailLinkSent.svelte';
  import Skeleton from '../components/Skeleton.svelte';

  let instanceName = $derived(getInstanceName());
  // An emailed link is the only account this page can start. Where the
  // quilt is closed to new accounts or has no mail, that is an invite's job.
  let byInvitation = $derived(getInviteOnly() || !getEmailEnabled());
  let patchCount = $derived(getInstanceStats().node_count || 0);

  const flow = createEmailLink(() => CREATOR_DESTINATION);

  let signInHref = `/login?mode=signin&redirect=${encodeURIComponent(CREATOR_DESTINATION)}`;
  let accountHref = `/feedback?topic=account&from=${encodeURIComponent('/start')}`;

  function go(href) {
    return (e) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(href);
    };
  }

  async function copyLink() {
    try {
      await navigator.clipboard.writeText(`${window.location.origin}/start`);
      showToast('Copied');
    } catch {
      showToast("Couldn't copy. Copy the address from your browser.", 'error');
    }
  }
</script>

<svelte:head>
  <title>Add your patch | {instanceName}</title>
</svelte:head>

<div class="start-page">
  {#if !isAuthChecked() || !isInstanceLoaded()}
    <Skeleton lines={6} />
  {:else if flow.past}
    <div class="start-block">
      <EmailLinkSent {flow} />
    </div>
  {:else}
    <div class="start-block">
      <h1>Add your patch to {instanceName}</h1>
      <p>A patch is your place on the quilt: a music venue, a food bank, a union chapter, an artist, a band. Create one and it's yours to run.</p>

      <a class="quilt-glimpse" href="/" onclick={go('/')}>
        <span class="glimpse-name">{instanceName}</span>
        <span class="glimpse-facts lt-muted">
          {#if patchCount > 0}
            {patchCount} patch{patchCount === 1 ? '' : 'es'} so far.{' '}
          {/if}
          See the quilt
        </span>
      </a>

      {#if isLoggedIn()}
        <a class="lt-btn lt-btn-primary" href={CREATOR_DESTINATION} onclick={go(CREATOR_DESTINATION)}>Create your patch</a>
      {:else if byInvitation}
        <p class="lt-muted">
          New accounts here are by invitation.
          <a href={accountHref} onclick={go(accountHref)}>Ask for one</a>.
        </p>
        <a class="lt-btn lt-btn-secondary" href={signInHref} onclick={go(signInHref)}>I have an account</a>
      {:else}
        <form class="start-form" onsubmit={(e) => { e.preventDefault(); flow.request(); }}>
          <label class="lt-label" for="start-email">Email address</label>
          <input
            class="lt-field"
            id="start-email"
            type="email"
            bind:value={flow.email}
            placeholder="you@example.com"
            required
            disabled={flow.loading}
          />
          <button type="submit" class="lt-btn lt-btn-primary" disabled={flow.loading || !flow.email.trim()}>
            {flow.loading ? 'Sending...' : 'Create your patch'}
          </button>
          <p class="start-hint lt-muted">We'll send you a sign-in link. No password needed.</p>
        </form>
        {#if flow.error}
          <p class="lt-error-text">{flow.error}</p>
        {/if}
        <p class="start-signin lt-muted">
          <a href={signInHref} onclick={go(signInHref)}>I have an account</a>
        </p>
      {/if}

      <p class="start-aside lt-muted">
        Every patch starts from <a href="/lining" onclick={go('/lining')}>the lining</a>, the shared baseline.
        <a href="/about" onclick={go('/about')}>What is Patchwork?</a>
      </p>

      {#if isLoggedIn()}
        <p class="start-aside lt-muted">
          Know someone who should have a patch? Send them this page.
          <button class="lt-btn-link" onclick={copyLink}>Copy link</button>
        </p>
      {/if}
    </div>
  {/if}
</div>

<style>
  .start-page {
    padding-top: 3rem;
    padding-bottom: 3rem;
  }

  .start-block {
    max-width: 34rem;
    margin: 0 auto;
  }

  .start-block h1 {
    margin: 0 0 0.75rem;
  }

  .start-block p {
    line-height: 1.55;
  }

  .start-block .lt-btn {
    margin-top: 0.5rem;
  }

  .quilt-glimpse {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    margin: 1.25rem 0 1rem;
    padding: 0.85rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    color: inherit;
    text-decoration: none;
  }

  .quilt-glimpse:hover {
    border-color: var(--color-primary);
  }

  .glimpse-name {
    font-weight: 600;
  }

  .glimpse-facts {
    font-size: 0.85rem;
  }

  .start-form {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.4rem;
    max-width: 22rem;
  }

  .start-form .lt-field {
    width: 100%;
  }

  .start-hint {
    margin: 0.25rem 0 0;
    font-size: 0.85rem;
  }

  .start-signin {
    margin: 0.75rem 0 0;
    font-size: 0.9rem;
  }

  .start-aside {
    margin-top: 2rem;
    font-size: 0.9rem;
  }

  .start-aside + .start-aside {
    margin-top: 0.75rem;
  }
</style>
