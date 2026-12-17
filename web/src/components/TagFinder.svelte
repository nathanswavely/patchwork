<script>
  /**
   * Every tag in the vocabulary, with a field to find one by typing: the
   * body of the filter sheet on a phone. (Desktop grows its chip row into a
   * card instead, FilterChips, with the same find rule from lib/tagFind.)
   * A vocabulary past a couple of dozen words is found by typing, not by
   * reading, so the field is always there.
   *
   * Toggling applies at once, like a chip in the row: the canvas behind is
   * how a person sees what a tag does, so there is no Apply step to wait on.
   * Tags stay in usage order (getRankedTags), the same order the row uses.
   *
   * The tag picker on a patch's forms is the same control in another mode:
   * a caller that passes `onPick` gives its own `tags` and takes each pick,
   * and nothing here touches the quilt's filter. With `limit` it starts as
   * the quilt's row does, the most-worn tags and "N more", and opens into
   * the field and the whole list in place. `beside` stands next to the
   * field (the picker's button for a word the list lacks), and `onNoMatch`
   * is Enter with nothing to take.
   */
  import { CaretDown, MagnifyingGlass } from 'phosphor-svelte';
  import {
    getRankedTags,
    getSelectedTags,
    toggleTag,
    resetFilters,
    getActiveFilterCount,
  } from '../stores/quilt.svelte.js';
  import { colorForTag, textOnColor } from '../lib/quiltTheme.js';
  import { findTags } from '../lib/tagFind.js';

  let {
    autofocus = false,
    find = $bindable(''),
    tags = null,
    onPick = null,
    limit = 0,
    disabled = false,
    beside = null,
    onNoMatch = null,
  } = $props();

  let picking = $derived(!!onPick);
  let all = $derived(tags ?? getRankedTags());
  let needle = $derived(find.trim());
  let count = $derived(picking ? 0 : getActiveFilterCount());

  // Closed, only the first few show and the field is behind "N more".
  let opened = $state(false);
  let open = $derived(!limit || opened || all.length <= limit);
  let shown = $derived(open ? findTags(all, find) : all.slice(0, limit));

  function pick(tag) {
    if (picking) onPick(tag);
    else toggleTag(tag);
  }

  function focusOnMount(node) {
    if (autofocus || opened) node.focus();
  }

  function close() {
    opened = false;
    find = '';
  }

  // Enter takes the first match, so typing "cer" and pressing Enter is the
  // whole act. The field empties so the next word starts fresh.
  function onFindKeydown(e) {
    if (e.key !== 'Enter' || !needle) return;
    if (!shown.length) {
      if (onNoMatch) {
        e.preventDefault();
        onNoMatch();
      }
      return;
    }
    e.preventDefault();
    pick(shown[0]);
    find = '';
  }
</script>

<div class="finder">
  {#if open}
    <div class="finder-top">
      <label class="finder-field">
        <MagnifyingGlass size={14} weight="bold" />
        <input
          class="lt-field"
          type="text"
          placeholder="Find a tag"
          aria-label="Find a tag"
          maxlength={picking ? 32 : undefined}
          bind:value={find}
          {disabled}
          onkeydown={onFindKeydown}
          use:focusOnMount
        />
      </label>
      {@render beside?.()}
      {#if opened}
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={close}>Done</button>
      {/if}
    </div>
  {/if}

  {#if shown.length}
    <div class="finder-tags lt-scroll-thin" role="group" aria-label="All tags">
      {#each shown as tag (tag)}
        {@const active = !picking && getSelectedTags().includes(tag)}
        <button
          type="button"
          class="lt-chip lt-resin"
          style="--lt-resin-color: {colorForTag(tag)}; {active ? `background: ${colorForTag(tag)}; border-color: ${colorForTag(tag)}; color: ${textOnColor(colorForTag(tag))};` : `border-color: ${colorForTag(tag)}40;`}"
          aria-pressed={picking ? undefined : active}
          {disabled}
          onclick={() => pick(tag)}
        >{tag}</button>
      {/each}
      {#if !open}
        <button
          type="button"
          class="finder-more"
          aria-expanded="false"
          onclick={() => { opened = true; }}
        >
          {all.length - limit} more <CaretDown size={11} weight="bold" />
        </button>
      {/if}
    </div>
  {:else if needle}
    <p class="lt-muted finder-none">No tag matches “{find.trim()}”.</p>
  {/if}

  {#if count > 0}
    <div class="finder-foot">
      <button class="finder-clear" onclick={resetFilters}>Clear</button>
    </div>
  {/if}
</div>

<style>
  /* Fills a bounded column (the popover, the sheet) and lets only the tag
     list scroll inside it. */
  .finder {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-height: 0;
  }

  .finder-top {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .finder-field {
    flex: 1;
    min-width: 0;
    position: relative;
    display: flex;
    align-items: center;
    color: var(--color-text-muted);
  }

  .finder-field :global(svg) {
    position: absolute;
    left: 10px;
    pointer-events: none;
  }

  .finder-field input {
    width: 100%;
    padding-left: 30px;
  }

  .finder-tags {
    display: flex;
    flex-wrap: wrap;
    align-content: flex-start;
    gap: 6px;
    min-height: 0;
    overflow-y: auto;
    /* Reaching either end must not hand the drag to the page behind. */
    overscroll-behavior: contain;
  }

  .lt-chip {
    padding: 5px 12px;
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--color-text);
    cursor: pointer;
    white-space: nowrap;
  }

  .finder-more {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    border: none;
    background: none;
    padding: 5px 6px;
    font-family: inherit;
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-text);
    white-space: nowrap;
    cursor: pointer;
  }

  .finder-more:hover {
    text-decoration: underline;
  }

  .finder-none {
    margin: 0;
    font-size: 0.85rem;
  }

  .finder-foot {
    display: flex;
    justify-content: flex-end;
  }

  .finder-clear {
    border: none;
    background: none;
    padding: 2px 6px;
    font-family: inherit;
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-primary);
    cursor: pointer;
  }

  .finder-clear:hover {
    text-decoration: underline;
  }
</style>
