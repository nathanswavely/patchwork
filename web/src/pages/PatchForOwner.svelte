<script>
  /**
   * The page a visitor sends to whoever runs an unclaimed patch
   * (docs/adr/2026-12-05-anyone-can-tell-the-owner.md). The patch page is
   * written to visitors; this one is written to the person it is about. It
   * says who made the listing, what is on it, what claiming does, and how
   * to have it taken down, and then hands them to the ordinary claim.
   *
   * The link proves nothing. Anyone can copy it and send it to anyone, so
   * nothing here skips a step of docs/adr/030: there is no token on the URL,
   * and the button leads to the same claim page "If it's yours, claim it"
   * does. Public, because the person it is for almost never has an account.
   */
  import { api } from '../lib/api.js';
  import { getParams, navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import { getInstanceName, getInviteOnly } from '../stores/quilt.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';

  let slug = $derived(getParams().slug || '');
  let instanceName = $derived(getInstanceName());
  let inviteOnly = $derived(getInviteOnly());

  let loading = $state(true);
  let notFound = $state(false);
  let failed = $state(false);
  let node = $state(null);
  let unclaimed = $state(false);
  let labelPublished = $state(false);

  $effect(() => {
    if (slug) load(slug);
  });

  async function load(s) {
    loading = true;
    notFound = false;
    failed = false;
    try {
      const [data, instance] = await Promise.all([
        api(`nodes/${s}`),
        api('instance').catch(() => null),
      ]);
      node = data.node || data;
      unclaimed = data.is_unclaimed === true;
      labelPublished = instance?.label?.published === true;
    } catch (e) {
      if (e.status === 404) notFound = true;
      else failed = true;
    } finally {
      loading = false;
    }
  }

  let claimPath = $derived(`/patches/${slug}/claim`);
  let patchPath = $derived(`/patches/${slug}`);
  // A signed-out owner arrives at the account step already told why they
  // are there (Login's owner context), and comes back to the claim after.
  let claimHref = $derived(
    isLoggedIn() ? claimPath : `/login?context=owner&redirect=${encodeURIComponent(claimPath)}`
  );
  let signInHref = $derived(`/login?mode=signin&redirect=${encodeURIComponent(claimPath)}`);
  let takedownHref = $derived(`/label?write=person_or_post&from=${encodeURIComponent(patchPath)}`);
  let accountHref = $derived(`/label?write=account&from=${encodeURIComponent(patchPath)}`);

  let eventCount = $derived(node?.upcoming_event_count || 0);
  let followerCount = $derived(node?.follower_count || 0);

  function go(href) {
    return (e) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(href);
    };
  }
</script>

<div class="owner-page">
  {#if loading || !isAuthChecked()}
    <Skeleton lines={6} />
  {:else if notFound}
    <div class="owner-block">
      <h1>No patch here</h1>
      <p class="lt-muted">It may have been taken down or renamed.</p>
      <a class="lt-btn lt-btn-secondary" href="/" onclick={go('/')}>Go to {instanceName}</a>
    </div>
  {:else if failed}
    <div class="owner-block">
      <h1>This didn't load</h1>
      <button class="lt-btn lt-btn-secondary" onclick={() => load(slug)}>Try again</button>
    </div>
  {:else if !unclaimed}
    <div class="owner-block">
      <h1>Someone already runs {node.name}</h1>
      <p class="lt-muted">If that should be you, ask them to add you.</p>
      <a class="lt-btn lt-btn-secondary" href={patchPath} onclick={go(patchPath)}>See the page</a>
    </div>
  {:else}
    <div class="owner-block">
      <h1>{node.name} is on {instanceName}</h1>
      <p>Someone made this page from what's already public, and thinks you run it. Nobody has claimed it yet.</p>

      <a class="patch-glimpse" href={patchPath} onclick={go(patchPath)}>
        <span class="glimpse-name">{node.name}</span>
        {#if node.description}
          <span class="glimpse-desc lt-muted">{node.description}</span>
        {/if}
        <span class="glimpse-facts lt-muted">
          {eventCount} upcoming event{eventCount === 1 ? '' : 's'}{' · '}{followerCount} follower{followerCount === 1 ? '' : 's'}
        </span>
      </a>

      <p>If it's yours, claim it to edit it, post events, or take it down.</p>

      {#if isLoggedIn()}
        <a class="lt-btn lt-btn-primary" href={claimHref} onclick={go(claimHref)}>Claim {node.name}</a>
      {:else if inviteOnly}
        <p class="lt-muted">
          New accounts here are by invitation.
          {#if labelPublished}
            <a href={accountHref} onclick={go(accountHref)}>Ask for one</a>.
          {:else}
            Ask whoever sent you this for one.
          {/if}
        </p>
        <a class="lt-btn lt-btn-secondary" href={signInHref} onclick={go(signInHref)}>I have an account</a>
      {:else}
        <a class="lt-btn lt-btn-primary" href={claimHref} onclick={go(claimHref)}>Claim {node.name}</a>
      {/if}

      <p class="owner-aside lt-muted">
        Not yours? Ignore this.
        {#if labelPublished}
          <a href={takedownHref} onclick={go(takedownHref)}>Ask to have it taken down</a>.
        {/if}
      </p>
    </div>
  {/if}
</div>

<style>
  .owner-page {
    padding-top: 3rem;
    padding-bottom: 3rem;
  }

  .owner-block {
    max-width: 34rem;
    margin: 0 auto;
  }


  .owner-block h1 {
    margin: 0 0 0.75rem;
  }


  .owner-block p {
    line-height: 1.55;
  }

  .owner-block .lt-btn {
    margin-top: 0.5rem;
  }

  .patch-glimpse {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    margin: 1.25rem 0 0.5rem;
    padding: 0.85rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    color: inherit;
    text-decoration: none;
  }

  .patch-glimpse:hover {
    border-color: var(--color-primary);
  }

  .glimpse-name {
    font-weight: 600;
  }

  .glimpse-desc {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
    font-size: 0.92rem;
  }

  .glimpse-facts {
    font-size: 0.85rem;
  }

  .owner-aside {
    margin-top: 2rem;
    font-size: 0.9rem;
  }
</style>
