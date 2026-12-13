<script>
  /**
   * The page somebody is sent to make a patch of their own
   * (docs/adr/2026-12-13-someone-can-be-sent-a-link-to-make-a-patch.md).
   * Written to a person who runs a group and has probably never seen this
   * quilt: it says what they are being asked to do, shows the quilt they
   * would be joining, and hands them to the ordinary creation form.
   *
   * A doorway, not an explanation. docs/adr/068 keeps the explaining to the
   * About page and /governance, so this page carries one sentence of
   * orientation (Welcome's own) and links to About for the rest. It lists
   * no features and must not start to.
   *
   * The link is the same for everybody and carries nothing: no token, no
   * inviter, no count. So it grants nothing either. On a quilt that takes
   * new accounts by invitation it says so and offers sign-in only.
   */
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import {
    getInstanceName, getInstanceStats, isInstanceLoaded, getInviteOnly,
  } from '../stores/quilt.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';

  const formPath = '/patches/new';

  let instanceName = $derived(getInstanceName());
  let inviteOnly = $derived(getInviteOnly());
  let patchCount = $derived(getInstanceStats().node_count || 0);

  // A signed-out person arrives at the account step already told why they
  // are there (Login's create context), and lands on the form after.
  let createHref = $derived(
    isLoggedIn() ? formPath : `/login?context=create&redirect=${encodeURIComponent(formPath)}`
  );
  let signInHref = `/login?mode=signin&redirect=${encodeURIComponent(formPath)}`;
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
  <title>Add your group | {instanceName}</title>
</svelte:head>

<div class="start-page">
  {#if !isAuthChecked() || !isInstanceLoaded()}
    <Skeleton lines={6} />
  {:else}
    <div class="start-block">
      <h1>Add your group to {instanceName}</h1>
      <p>Each patch here is a group: a band, a venue, a club, a collective. Make one for yours and you run it.</p>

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
        <a class="lt-btn lt-btn-primary" href={createHref} onclick={go(createHref)}>Create your patch</a>
      {:else if inviteOnly}
        <p class="lt-muted">
          New accounts here are by invitation.
          <a href={accountHref} onclick={go(accountHref)}>Ask for one</a>.
        </p>
        <a class="lt-btn lt-btn-secondary" href={signInHref} onclick={go(signInHref)}>I have an account</a>
      {:else}
        <a class="lt-btn lt-btn-primary" href={createHref} onclick={go(createHref)}>Create your patch</a>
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
          Know someone who runs a group? Send them this page.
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
