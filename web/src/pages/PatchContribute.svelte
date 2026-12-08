<script>
  /**
   * How to add this patch's events without review
   * (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
   * decision 11).
   *
   * One question, answered by the state the patch and the reader are in. On
   * an unclaimed patch the answer is the trusted-contributor grant, asked of
   * an instance admin (TrustAsk). On an active one it is membership, offered
   * by the patch's own policy (JoinToPost). Somebody who already posts here
   * directly is told so and handed the form.
   *
   * It exists so the ask can be linked to: from the event form's hint, the
   * patch page, the events tab, and the event a suggester lands on when
   * their suggestion is approved. It is still not a rank to go looking for.
   * It has no entry in navigation or account settings, it is about one
   * patch's calendar, and it asks about that patch and no other.
   *
   * Public. A signed-out reader gets the same explanation and a way to sign
   * in, since the people this is for include ones who have never had an
   * account here.
   */
  import { api } from '../lib/api.js';
  import { getParams, navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAuthChecked, isAdmin } from '../stores/auth.svelte.js';
  import { getMembershipRoles } from '../stores/memberships.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import TrustAsk from '../components/TrustAsk.svelte';
  import JoinToPost from '../components/JoinToPost.svelte';

  let slug = $derived(getParams().slug || '');

  let loading = $state(true);
  let notFound = $state(false);
  let failed = $state(false);
  let node = $state(null);
  let unclaimed = $state(false);
  let viewerTrusted = $state(false);
  let liningStatus = $state('');
  let trustCanAsk = $state(false);

  $effect(() => {
    if (slug) load(slug);
  });

  async function load(s) {
    loading = true;
    notFound = false;
    failed = false;
    try {
      const data = await api(`nodes/${s}`);
      node = data.node || data;
      unclaimed = data.is_unclaimed === true;
      viewerTrusted = data.viewer_trusted === true;
      liningStatus = data.lining_status || '';
    } catch (e) {
      if (e.status === 404) notFound = true;
      else failed = true;
    } finally {
      loading = false;
    }
  }

  let role = $derived(getMembershipRoles().get(slug) || '');
  let isMember = $derived(role === 'member' || role === 'admin');
  let trustPatch = $derived(node ? { id: node.id, slug: node.slug, name: node.name } : null);

  let patchPath = $derived(`/patches/${slug}`);
  let claimPath = $derived(`/patches/${slug}/claim`);
  let addPath = $derived(`/events/new?node=${slug}`);
  let signInHref = $derived(`/login?mode=signin&redirect=${encodeURIComponent(`/patches/${slug}/contribute`)}`);

  function go(path) {
    return (e) => {
      e.preventDefault();
      navigate(path);
    };
  }
</script>

<div class="contribute-page lt-fade-in">
  {#if loading || !isAuthChecked()}
    <Skeleton lines={5} height="1rem" />
  {:else if notFound}
    <h1>No patch here</h1>
    <p class="lt-muted">It may have been taken down or renamed.</p>
  {:else if failed}
    <h1>This didn't load</h1>
    <button class="lt-btn lt-btn-secondary" onclick={() => load(slug)}>Try again</button>
  {:else}
    <h1>Add events to {node.name} without review</h1>

    {#if unclaimed}
      <p class="lt-muted">
        Nobody has claimed this patch, so an instance admin reviews each event
        suggested for it. A trusted contributor skips that review.
      </p>

      {#if isAdmin() || viewerTrusted}
        <div class="lt-card status-card">
          <h2>{viewerTrusted ? "You're a trusted contributor here" : 'You add events here as an instance admin'}</h2>
          <p>Your events appear without review.</p>
          <div class="lt-actions">
            <a class="lt-btn lt-btn-primary" href={addPath} onclick={go(addPath)}>Add an event</a>
          </div>
        </div>
      {:else}
        {#if !isLoggedIn() || trustCanAsk}
          <p class="can-label lt-muted">A trusted contributor here can:</p>
          <ul class="can-list">
            <li>Post events directly</li>
            <li>Make an event repeat</li>
            <li>Upload events from a spreadsheet</li>
            <li>Attach a calendar feed</li>
          </ul>
        {/if}
        {#if isLoggedIn()}
          <TrustAsk page patch={trustPatch} bind:canAsk={trustCanAsk} />
        {:else}
          <div class="lt-actions">
            <a class="lt-btn lt-btn-primary" href={signInHref} onclick={go(signInHref)}>Sign in to ask</a>
            <a class="lt-btn lt-btn-secondary" href={patchPath} onclick={go(patchPath)}>Back</a>
          </div>
        {/if}
        <p class="aside lt-muted">
          Run this place? <a href={claimPath} onclick={go(claimPath)}>Claim it.</a>
        </p>
      {/if}
    {:else}
      <p class="lt-muted">Members of {node.name} post events directly.</p>

      {#if isMember || viewerTrusted || isAdmin()}
        <div class="lt-card status-card">
          <h2>
            {#if isMember}
              You're {role === 'admin' ? 'an admin' : 'a member'} here
            {:else if viewerTrusted}
              You're a trusted contributor here
            {:else}
              You add events here as an instance admin
            {/if}
          </h2>
          <p>Your events appear without review.</p>
          <div class="lt-actions">
            <a class="lt-btn lt-btn-primary" href={addPath} onclick={go(addPath)}>Add an event</a>
          </div>
        </div>
      {:else if node.moved_to}
        <p>{node.name} has moved and takes no suggestions here.</p>
        <div class="lt-actions">
          <a class="lt-btn lt-btn-secondary" href={patchPath} onclick={go(patchPath)}>Back</a>
        </div>
      {:else if node.membership_policy === 'invite_only'}
        <p>{node.name} adds members by invitation. You can still suggest an event, and its admins review it.</p>
        <div class="lt-actions">
          <a class="lt-btn lt-btn-primary" href={addPath} onclick={go(addPath)}>Suggest an event</a>
          <a class="lt-btn lt-btn-secondary" href={patchPath} onclick={go(patchPath)}>Back</a>
        </div>
      {:else}
        <JoinToPost
          page
          {slug}
          patchName={node.name}
          membershipPolicy={node.membership_policy}
          {liningStatus}
        />
      {/if}
    {/if}
  {/if}
</div>

<style>
  .contribute-page {
    max-width: var(--pw-measure-narrow);
  }

  h1 {
    font-size: 1.4rem;
    margin-bottom: 0.25rem;
  }

  h1 + .lt-muted {
    margin-bottom: 1.5rem;
    font-size: 0.88rem;
  }

  .can-label {
    margin: 0 0 0.25rem;
    font-size: 0.88rem;
  }

  .can-list {
    margin: 0 0 1.25rem;
    padding-left: 1.25rem;
  }

  .status-card {
    margin-top: 1rem;
  }

  .status-card h2 {
    font-size: 1.1rem;
    margin: 0 0 0.4rem;
  }

  .status-card p {
    margin: 0 0 0.75rem;
  }

  .aside {
    margin-top: 1.25rem;
    font-size: 0.88rem;
  }
</style>
