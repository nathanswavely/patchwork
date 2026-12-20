<script>
  /**
   * The What's new page (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md):
   * one document this quilt's stewards write. Public and readable logged
   * out. A quilt that has written nothing has no such page, so the server
   * answers 404 and this says the page is not there.
   *
   * It shows no unread state and no "since you last visited", and must not:
   * a page that tracked who had read it would be a second broadcast
   * (docs/adr/076). It is read by whoever opens it.
   */
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { getInstanceName } from '../stores/quilt.svelte.js';
  import { formatDay } from '../lib/datetime.js';
  import MarkdownRenderer from '../components/MarkdownRenderer.svelte';
  import MadeWithAI from '../components/MadeWithAI.svelte';
  import Skeleton from '../components/Skeleton.svelte';
  import ErrorState from '../components/ErrorState.svelte';

  let instanceName = $derived(getInstanceName());
  let loading = $state(true);
  let error = $state('');
  let notFound = $state(false);
  let page = $state(null);

  $effect(() => {
    api('whats-new')
      .then((d) => { page = d; })
      .catch((e) => {
        if (e.status === 404) notFound = true;
        else error = e.message || 'Failed to load';
      })
      .finally(() => { loading = false; });
  });

  function go(e, href) {
    e.preventDefault();
    navigate(href);
  }
</script>

<svelte:head>
  <title>{notFound ? 'Page not found' : "What's new"} | {instanceName}</title>
</svelte:head>

<div class="whats-new lt-fade-in">
  {#if loading}
    <Skeleton lines={8} />
  {:else if notFound}
    <header class="wn-header">
      <h1>Page not found</h1>
    </header>
    <p class="lt-muted">{instanceName} does not keep a What's new page.</p>
    <p><a href="/" class="lt-btn lt-btn-secondary" onclick={(e) => go(e, '/')}>Back to Quilt</a></p>
  {:else if error}
    <ErrorState message={error} />
  {:else}
    <header class="wn-header">
      <h1>What's new</h1>
      <p class="lt-muted wn-by">
        Written by the stewards of {instanceName}.{#if page.updated_at}{' '}Last changed {formatDay(page.updated_at)}.{/if}
        <MadeWithAI value={page.ai_use} />
      </p>
    </header>

    <section class="wn-prose">
      <MarkdownRenderer content={page.markdown} />
    </section>
  {/if}
</div>

<style>
  /* No horizontal padding: .social-main owns the gutter (docs/adr/038). */
  .whats-new {
    max-width: var(--pw-measure);
    margin: 0 auto;
    padding: 32px 0 64px;
  }

  .wn-header {
    margin-bottom: 20px;
  }
  .wn-header h1 {
    margin: 0 0 6px;
    font-size: 1.6rem;
  }
  .wn-by {
    margin: 0;
    font-size: 0.85rem;
  }
</style>
