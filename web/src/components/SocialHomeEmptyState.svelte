<script>
  import { navigate } from '../stores/router.svelte.js';
  import { scopedPath, surfaceForRoute } from '../lib/scope.js';
  import { OPEN_SQUARE_HREF } from '../lib/openSquare.js';
  import {
    getSelectedTags,
    getSearchQuery,
    getSubmissionsEnabled,
    resetFilters,
    setInViewOnly,
  } from '../stores/quilt.svelte.js';

  let {
    notFollowingActive,
    sorted,
    ordered,
    inViewActive,
    quiltScope,
    routeName,
    pressNotFollowing,
  } = $props();
</script>

<div class="cards-empty">
  {#if notFollowingActive && sorted.length > 0 && ordered.length === 0}
    <!-- The lens that hides what the reader holds left nothing:
         every patch that matches is already theirs. Named, with the
         one step back, like every lens that empties the list
         (docs/adr/033). -->
    <p class="lt-muted">
      You already follow every patch{getSelectedTags().length > 0 || getSearchQuery().trim() ? ' that matches your filter' : ' here'}.
    </p>
    <div class="empty-actions">
      <button class="lt-btn lt-btn-secondary" onclick={pressNotFollowing}>Show them all</button>
    </div>
  {:else if inViewActive && ordered.length > 0}
    <!-- The lens narrowed to nothing while the quilt still holds
         patches: say how many, and offer the one step back. -->
    <p class="lt-muted">
      No patches in view. {ordered.length} elsewhere on the quilt.
    </p>
    <div class="empty-actions">
      <button class="lt-btn lt-btn-secondary" onclick={() => setInViewOnly(false)}>Show them all</button>
    </div>
  {:else if getSelectedTags().length > 0 || getSearchQuery().trim()}
    <!-- Name the active lenses (docs/adr/033): composed narrowing
         must explain itself where it produces nothing. -->
    <p class="lt-muted">
      No patches match your filter{quiltScope === 'my' ? ' in My Quilt' : ''}.
    </p>
    <div class="empty-actions">
      <button class="lt-btn lt-btn-secondary" onclick={resetFilters}>Clear filter</button>
      {#if quiltScope === 'my'}
        <button class="lt-btn lt-btn-secondary" onclick={() => navigate(scopedPath(surfaceForRoute(routeName) || 'quilt', 'local'))}>Search the whole quilt</button>
      {/if}
      {#if getSearchQuery().trim() && getSubmissionsEnabled()}
        <button class="lt-btn lt-btn-secondary" onclick={() => navigate(`/submit?name=${encodeURIComponent(getSearchQuery().trim())}`)}>Suggest a patch</button>
      {/if}
    </div>
  {:else if quiltScope === 'my'}
    <!-- An empty My Quilt (docs/adr/2026-12-04-a-signed-in-person-
         starts-on-their-own-quilt.md): someone who has followed
         nothing yet, so the list names the two ways out. -->
    <p class="lt-muted">Patches you follow and join are listed here.</p>
    <div class="empty-actions">
      <button class="lt-btn lt-btn-primary" onclick={() => navigate(OPEN_SQUARE_HREF)}>Find patches</button>
      <button class="lt-btn lt-btn-secondary" onclick={() => navigate(scopedPath(surfaceForRoute(routeName) || 'quilt', 'local'))}>Browse the whole quilt</button>
    </div>
  {:else}
    <p class="lt-muted">No patches here yet.</p>
    {#if getSubmissionsEnabled()}
      <a href="/submit" class="suggest-link" onclick={(e) => { e.preventDefault(); navigate('/submit'); }}>Know a group that belongs here? Suggest a patch</a>
    {/if}
  {/if}
</div>

<style>
  /* Plain text in the panel. It was a glass card of its own when the
     cards floated loose over the quilt; inside a card it would be a card
     in a card. */
  .cards-empty {
    text-align: center;
    padding: 1.25rem;
  }

  .cards-empty .suggest-link {
    display: inline-block;
    margin-top: 0.5rem;
  }

  .empty-actions {
    display: flex;
    justify-content: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 0.75rem;
  }

  .suggest-link {
    font-size: 0.8rem;
    font-weight: 600;
    color: var(--color-text-muted);
    text-decoration: none;
  }

  .suggest-link:hover {
    color: var(--color-primary);
  }
</style>
