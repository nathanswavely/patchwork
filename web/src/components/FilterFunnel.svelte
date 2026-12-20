<script>
  /**
   * The Events page's tag filter: the funnel button, the panel it opens
   * (every tag, with a field to find one: TagFinder, the phone sheet's
   * body), and a row of the filters in force.
   *
   * The page used to show the first tags that fit and "N more". People read
   * the tags that happened to fit as filters already on, so the only chips
   * on the page now are ones somebody picked, and each takes itself off.
   *
   * Two roots, so the page can stand the button on the date filter's line
   * and give the row its own.
   *
   * On the whole-quilt list the panel also lists the patches whose events
   * the reader muted, each with Unmute, at its foot
   * (docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md).
   * A mute is not a filter: it is not counted on the button, and Clear
   * leaves it alone.
   */
  import { X } from 'phosphor-svelte';
  import {
    getAllTags,
    getSelectedTags,
    toggleTag,
    getSearchQuery,
    setSearchQuery,
    resetFilters,
    getActiveFilterCount,
  } from '../stores/quilt.svelte.js';
  import { colorForTag, textOnColor } from '../lib/quiltTheme.js';
  import FunnelButton from './FunnelButton.svelte';
  import TagFinder from './TagFinder.svelte';

  let {
    // [{ node_id, name }] — empty everywhere but the whole-quilt list.
    muted = [],
    onUnmute = null,
    open = $bindable(false),
  } = $props();

  let unmuting = $state('');

  async function unmute(p) {
    if (unmuting || !onUnmute) return;
    unmuting = p.node_id;
    try {
      await onUnmute(p);
    } finally {
      unmuting = '';
    }
  }

  let wrapEl = $state(null);
  let count = $derived(getActiveFilterCount());
  let query = $derived(getSearchQuery());

  function onWindowClick(e) {
    if (open && !e.composedPath().includes(wrapEl)) open = false;
  }

  function onWindowKeydown(e) {
    if (open && e.key === 'Escape') open = false;
  }
</script>

<svelte:window onclick={onWindowClick} onkeydown={onWindowKeydown} />

{#if getAllTags().length > 0 || query.trim() || muted.length > 0}
  <div class="funnel" bind:this={wrapEl}>
    <FunnelButton
      label="Filter"
      {count}
      on={open}
      expanded={open}
      onclick={() => { open = !open; }}
    />
    {#if open}
      <div class="funnel-panel" role="dialog" aria-label="Filter by tag">
        {#if getAllTags().length > 0}
          <TagFinder />
        {/if}
        {#if muted.length > 0}
          <div class="muted-patches">
            <h3 class="muted-head">Muted patches</h3>
            <ul class="muted-list">
              {#each muted as p (p.node_id)}
                <li class="muted-row">
                  <span class="muted-name">{p.name}</span>
                  <button
                    class="lt-btn lt-btn-link lt-btn-sm"
                    disabled={unmuting === p.node_id}
                    onclick={() => unmute(p)}
                  >Unmute</button>
                </li>
              {/each}
            </ul>
          </div>
        {/if}
      </div>
    {/if}
  </div>

  {#if count > 0}
    <div class="funnel-active">
      {#if query.trim()}
        <!-- The search chip: the query's standing form, set only by the
             search dropdown's action row. -->
        <button
          class="lt-chip lt-resin search-chip"
          onclick={() => setSearchQuery('')}
          title={`Showing matches for “${query}”. Click to clear.`}
        >
          <span class="search-chip-q">“{query}”</span>
          <X size={11} weight="bold" />
        </button>
      {/if}
      {#each getSelectedTags() as tag (tag)}
        <button
          class="lt-chip lt-resin"
          style="--lt-resin-color: {colorForTag(tag)}; background: {colorForTag(tag)}; border-color: {colorForTag(tag)}; color: {textOnColor(colorForTag(tag))};"
          aria-label="Remove {tag}"
          onclick={() => toggleTag(tag)}
        >
          {tag}
          <X size={11} weight="bold" />
        </button>
      {/each}
      <button class="funnel-clear" onclick={resetFilters}>Clear</button>
    </div>
  {/if}
{/if}

<style>
  .funnel {
    position: relative;
  }

  /* Bounded, so only the tags scroll and the find field stays. */
  .funnel-panel {
    position: absolute;
    top: calc(100% + 6px);
    left: 0;
    z-index: 20;
    display: flex;
    flex-direction: column;
    width: min(440px, calc(100vw - 2rem));
    max-height: min(60vh, 420px);
    padding: 14px 16px;
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: 12px;
    box-shadow: 0 8px 24px var(--color-shadow);
  }

  /* On a phone the button is at the right edge, so the panel opens
     leftward and stays on screen. */
  @media (max-width: 768px) {
    .funnel-panel {
      left: auto;
      right: 0;
      width: calc(100vw - 1.5rem);
    }
  }

  /* At the foot of the panel, under the tags, which scroll above it. */
  .muted-patches {
    flex: 0 0 auto;
    margin-top: 12px;
    padding-top: 10px;
    border-top: 1px solid var(--color-border);
  }

  .muted-head {
    margin: 0 0 4px;
    color: var(--color-text-muted);
    font-size: 0.6875rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }

  .muted-list {
    margin: 0;
    padding: 0;
    list-style: none;
    max-height: 9rem;
    overflow-y: auto;
  }

  .muted-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: var(--lt-target);
  }

  .muted-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .funnel-active {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .lt-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: var(--pw-canvas-control-h);
    padding: 0 12px;
    font-size: 0.75rem;
    font-weight: 600;
    cursor: pointer;
    white-space: nowrap;
  }

  .search-chip {
    background: var(--color-primary);
    border-color: var(--color-primary);
    color: var(--color-btn-on-primary);
    --lt-resin-color: var(--color-primary);
  }

  .search-chip-q {
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .funnel-clear {
    height: var(--pw-canvas-control-h);
    border: none;
    background: none;
    padding: 0 6px;
    font-family: inherit;
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-primary);
    cursor: pointer;
  }

  .funnel-clear:hover {
    text-decoration: underline;
  }
</style>
