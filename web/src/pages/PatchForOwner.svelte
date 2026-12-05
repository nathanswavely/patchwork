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
      <p class="lt-muted">This link doesn't lead to a patch on {instanceName}. It may have been taken down or renamed.</p>
      <a class="lt-btn lt-btn-secondary" href="/" onclick={go('/')}>See {instanceName}</a>
    </div>
  {:else if failed}
    <div class="owner-block">
      <h1>This didn't load</h1>
      <p class="lt-muted">Something went wrong reaching {instanceName}. Try again in a moment.</p>
      <button class="lt-btn lt-btn-secondary" onclick={() => load(slug)}>Try again</button>
    </div>
  {:else if !unclaimed}
    <div class="owner-block">
      <h1>{node.name} is already run by someone</h1>
      <p class="lt-muted">
        Somebody has claimed this patch, so it's theirs to run. If that should
        be you, ask them to add you as an admin.
      </p>
      <a class="lt-btn lt-btn-secondary" href={patchPath} onclick={go(patchPath)}>See {node.name}</a>
    </div>
  {:else}
    <div class="owner-block">
      <p class="owner-kicker">Someone thinks this is yours</p>
      <h1>{node.name} has a page on {instanceName}</h1>
      <p>
        {instanceName} is a shared calendar and map of what's going on around
        here. Someone in the community put {node.name} on it, using what was
        already public, and sent you this link because they think you run it.
        Nobody runs the page yet.
      </p>

      <a class="patch-glimpse" href={patchPath} onclick={go(patchPath)}>
        <span class="glimpse-name">{node.name}</span>
        {#if node.description}
          <span class="glimpse-desc lt-muted">{node.description}</span>
        {/if}
        <span class="glimpse-facts lt-muted">
          {eventCount} upcoming event{eventCount === 1 ? '' : 's'}{' · '}{followerCount} following
        </span>
      </a>

      <h2>If it's yours</h2>
      <p>
        Claim it, and it's yours to run: fix the description, post events,
        decide who else helps run it, or take it down. Claiming asks you to
        show it's yours, through your website's domain, an email address at
        it, or a note to the people who run {instanceName}.
      </p>

      {#if isLoggedIn()}
        <a class="lt-btn lt-btn-primary" href={claimHref} onclick={go(claimHref)}>Claim {node.name}</a>
      {:else if inviteOnly}
        <p class="lt-muted">
          New accounts on {instanceName} are by invitation.
          {#if labelPublished}
            <a href={accountHref} onclick={go(accountHref)}>Ask the people who run {instanceName} for one</a>,
            then come back to this link.
          {:else}
            Ask whoever sent you this link to put you in touch with the people who run it.
          {/if}
        </p>
        <a class="lt-btn lt-btn-secondary" href={signInHref} onclick={go(signInHref)}>I have an account</a>
      {:else}
        <a class="lt-btn lt-btn-primary" href={claimHref} onclick={go(claimHref)}>Claim {node.name}</a>
        <p class="owner-aside lt-muted">
          You'll make an account first. It takes a minute and needs no password.
        </p>
      {/if}

      <h2>If it isn't</h2>
      <p class="lt-muted">
        You can ignore this. Nothing happens unless you claim it, and nobody
        is told whether you opened the link.
      </p>

      <h2>If you'd rather not be listed</h2>
      <p class="lt-muted">
        Claim it and take it down from its settings.
        {#if labelPublished}
          Or <a href={takedownHref} onclick={go(takedownHref)}>ask the people who run {instanceName}</a> to take it down for you.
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

  .owner-kicker {
    margin: 0 0 0.25rem;
    font-size: 0.8rem;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--color-text-muted);
  }

  .owner-block h1 {
    margin: 0 0 0.75rem;
  }

  .owner-block h2 {
    margin: 2rem 0 0.5rem;
    font-size: 1.05rem;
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
    margin-top: 0.5rem;
    font-size: 0.9rem;
  }
</style>
