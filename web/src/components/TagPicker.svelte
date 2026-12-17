<script>
  /**
   * Tag picker — a patch admin picks tags from the instance-curated
   * vocabulary (docs/adr/021). Order matters: the list order is the stored
   * priority order, and the first motif-bearing tag derives the patch's
   * motif when no explicit motif is chosen. Reorder (TagReorderLink, which
   * the page puts in its Tags heading) swaps each picked
   * chip's remove mark for two arrows, and each half of the chip is the
   * target for its arrow, so a thumb never has to find the arrow itself.
   *
   * A word that is not in the vocabulary can be suggested (docs/adr/114).
   * Suggestions are kept in their own array rather than mixed into the
   * picked ones, because they travel on their own request field: the server
   * still rejects an unknown name in `tags`, so a typo stays a typo instead
   * of quietly coining vocabulary.
   *
   * `pending` are suggestions already awaiting review on this patch. They are
   * shown so an admin can see what they asked for, and withdrawn through
   * `onWithdraw` rather than by editing the array, because taking a
   * suggestion back is an explicit act.
   *
   * The new-word field appears only where a word will actually go somewhere,
   * and the caller says where:
   *
   *   onSuggest         sends it now (Patch Settings). Suggesting there used
   *                     to wait for Save tags, so a word suggested and then
   *                     left behind never reached the queue, while its chip
   *                     already read as waiting on an admin.
   *   deferSuggestions  collects it in `suggested` for a form that sends it
   *                     on submit (patch creation).
   *
   * An instance admin curates the vocabulary, so for them the field creates
   * the tag outright and picks it, rather than asking themselves and then
   * approving their own request.
   *
   * The list is the quilt's own tag finder (TagFinder) in its picking mode:
   * the most-worn tags and "N more", which opens the field and the whole
   * list in place. Sixty chips on the page were a wall to scroll past on a
   * phone. The same field takes the new word.
   */
  import { onMount } from 'svelte';
  import { getTagVocabulary, getRankedTags, loadTags } from '../stores/quilt.svelte.js';
  import { isAdmin } from '../stores/auth.svelte.js';
  import { api } from '../lib/api.js';
  import { colorForTag, textOnColor } from '../lib/quiltTheme.js';
  import { MOTIFS } from '../lib/patchIcons.js';
  import { X, Plus, ArrowLeft, ArrowRight } from 'phosphor-svelte';
  import TagFinder from './TagFinder.svelte';
  import { findTags } from '../lib/tagFind.js';

  let {
    selected = $bindable([]),
    suggested = $bindable([]),
    pending = [],
    onWithdraw = null,
    onSuggest = null,
    deferSuggestions = false,
    reordering = $bindable(false),
    disabled = false,
  } = $props();

  // An instance admin adds to the vocabulary; anyone else asks for a word.
  let creates = $derived(isAdmin());
  let showNewWord = $derived(creates || !!onSuggest || deferSuggestions);

  onMount(() => {
    if (getTagVocabulary().length === 0) loadTags();
  });

  let vocabulary = $derived(getTagVocabulary());

  let draft = $state('');
  let typed = $derived(normalize(draft));
  // In the quilt's usage order, as its filter row is.
  let availableNames = $derived(getRankedTags().filter(t => !selected.includes(t)));
  // A word the vocabulary does not have, so the field can add or suggest it.
  let isNewWord = $derived(!!typed && !vocabulary.some(t => t.name === typed));
  let noMatch = $derived(!!draft.trim() && findTags(availableNames, draft).length === 0);
  // How many tags show before "N more".
  const UP_FRONT = 8;
  let draftError = $state('');
  let sending = $state(false);

  /**
   * Mirrors normalizeTagName in internal/handler/tags.go. The server
   * normalizes regardless; doing it here means the chip says what will
   * actually be saved.
   */
  function normalize(raw) {
    return (raw || '')
      .normalize('NFC')
      .trim()
      .replace(/[\s_-]+/g, '-')
      .replace(/[^\p{L}\p{N}-]/gu, '')
      .toLowerCase()
      .replace(/^-+|-+$/g, '')
      .slice(0, 32)
      .replace(/-+$/g, '');
  }

  function add(name) {
    if (disabled || selected.includes(name)) return;
    selected = [...selected, name];
    draft = '';
    draftError = '';
  }

  function remove(name) {
    if (disabled) return;
    selected = selected.filter(t => t !== name);
  }

  // The switch is TagReorderLink, in the page's Tags heading, bound to
  // `reordering`. Order needs two tags, so the mode ends itself when fewer
  // are left, and does not come back on its own when one is added.
  let moving = $derived(reordering && selected.length > 1);
  $effect(() => {
    if (reordering && selected.length < 2) reordering = false;
  });

  function move(i, by) {
    const to = i + by;
    if (disabled || to < 0 || to >= selected.length) return;
    const next = [...selected];
    [next[i], next[to]] = [next[to], next[i]];
    selected = next;
  }

  async function addNewWord() {
    if (disabled || sending) return;
    const name = normalize(draft);
    draftError = '';
    if (!name) {
      draftError = creates ? 'Enter a tag name.' : 'Enter a word to suggest.';
      return;
    }
    const known = vocabulary.find(t => t.name === name);
    if (known) {
      // Already in the vocabulary, so it is an ordinary pick and never
      // reaches the queue.
      add(known.name);
      draft = '';
      return;
    }
    if (creates) {
      sending = true;
      try {
        // CreateTag approves a pending or declined row of the same name
        // rather than colliding, so this also settles anyone else's
        // suggestion of the word.
        const tag = await api('admin/tags', { method: 'POST', body: { name } });
        await loadTags();
        add(tag?.name || name);
        draft = '';
      } catch (e) {
        draftError = e.message || 'Failed to add tag';
      } finally {
        sending = false;
      }
      return;
    }
    if (pending.includes(name) || suggested.includes(name)) {
      draftError = `${name} is already waiting for review.`;
      return;
    }
    if (onSuggest) {
      sending = true;
      try {
        await onSuggest(name);
        draft = '';
      } catch (e) {
        draftError = e.message || 'Failed to suggest tag';
      } finally {
        sending = false;
      }
      return;
    }
    suggested = [...suggested, name];
    draft = '';
  }

  function removeSuggestion(name) {
    if (disabled) return;
    suggested = suggested.filter(t => t !== name);
  }

  function motifFor(name) {
    const tag = vocabulary.find(t => t.name === name);
    return tag?.motif && MOTIFS[tag.motif] ? MOTIFS[tag.motif] : null;
  }
</script>

<div class="tag-picker">
  {#if selected.length > 0}
    <div class="lt-chips selected-chips" role="list" aria-label="Selected tags, in priority order">
      {#each selected as name, i (name)}
        {@const color = colorForTag(name)}
        {@const motif = motifFor(name)}
        <span class="lt-chip" class:chip-moving={moving} role="listitem" style="background: {color}; color: {textOnColor(color)};">
          {#if moving}
            <button
              type="button"
              class="chip-half chip-half-earlier"
              onclick={() => move(i, -1)}
              disabled={disabled || i === 0}
              aria-label="Move {name} earlier"
            ><ArrowLeft size={14} weight="bold" /></button>
          {/if}
          <span class="chip-name">
            {#if motif}
              {@const MotifIcon = motif.component}
              <MotifIcon size={12} weight="fill" />
            {/if}
            {name}
          </span>
          {#if moving}
            <button
              type="button"
              class="chip-half chip-half-later"
              onclick={() => move(i, 1)}
              disabled={disabled || i === selected.length - 1}
              aria-label="Move {name} later"
            ><ArrowRight size={14} weight="bold" /></button>
          {:else}
            <button
              type="button"
              class="lt-chip-remove"
              onclick={() => remove(name)}
              {disabled}
              title="Remove"
              aria-label="Remove {name}"
            ><X size={12} weight="bold" /></button>
          {/if}
        </span>
      {/each}
    </div>
  {/if}

  {#if pending.length > 0 || suggested.length > 0}
    <div class="lt-chips" role="list" aria-label="Suggested tags awaiting review">
      {#each pending as name (name)}
        <span class="lt-chip lt-chip-pending" role="listitem">
          {name}
          <span class="pending-note">waiting</span>
          {#if onWithdraw}
            <button
              type="button"
              class="lt-chip-remove"
              onclick={() => onWithdraw(name)}
              {disabled}
              title="Withdraw"
              aria-label="Withdraw {name}"
            ><X size={12} weight="bold" /></button>
          {/if}
        </span>
      {/each}
      {#each suggested as name (name)}
        <span class="lt-chip lt-chip-pending" role="listitem">
          {name}
          <span class="pending-note">to suggest</span>
          <button
            type="button"
            class="lt-chip-remove"
            onclick={() => removeSuggestion(name)}
            {disabled}
            title="Remove"
            aria-label="Remove {name}"
          ><X size={12} weight="bold" /></button>
        </span>
      {/each}
    </div>
  {/if}

  {#snippet newWord()}
    {#if showNewWord}
      {#if isNewWord}
        <button
          type="button"
          class="lt-btn lt-btn-secondary lt-btn-sm"
          onclick={addNewWord}
          disabled={disabled || sending}
        ><Plus size={12} weight="bold" /> {creates ? 'Add tag' : 'Suggest'}</button>
      {/if}
    {/if}
  {/snippet}

  {#if vocabulary.length === 0}
    <p class="lt-muted empty-hint">No tags yet. The instance admin curates the list.</p>
  {/if}
  {#if vocabulary.length > 0 || showNewWord}
    <TagFinder
      bind:find={draft}
      tags={availableNames}
      onPick={add}
      limit={UP_FRONT}
      disabled={disabled || sending}
      beside={newWord}
      onNoMatch={showNewWord ? addNewWord : null}
    />
  {/if}

  {#if draftError}
    <p class="lt-muted suggest-hint error-hint">{draftError}</p>
  {:else if showNewWord && isNewWord && noMatch}
    {#if creates}
      <p class="lt-muted suggest-hint">A tag added here joins the quilt's tags right away.</p>
    {:else if onSuggest}
      <p class="lt-muted suggest-hint">
        A suggestion is sent for review right away. Until an admin adds it to
        the quilt's tags, only this patch's admins see it.
      </p>
    {:else}
      <p class="lt-muted suggest-hint">
        Suggestions are sent for review with this form. Until an admin adds
        one to the quilt's tags, only this patch's admins see it.
      </p>
    {/if}
  {/if}
</div>

<style>
  .tag-picker {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .selected-chips .lt-chip {
    border-color: transparent;
    cursor: default;
    font-weight: 500;
  }

  .chip-name {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }

  /* Each half of a chip being reordered is one button, with its arrow at
     the outer edge. The name sits above them and lets the tap through. */
  .chip-moving {
    position: relative;
    padding-inline: 2rem;
  }

  .chip-moving .chip-name {
    position: relative;
    pointer-events: none;
  }

  .chip-half {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 50%;
    display: flex;
    align-items: center;
    padding: 0 0.6rem;
    border: 0;
    background: none;
    color: inherit;
    cursor: pointer;
  }

  .chip-half-earlier {
    left: 0;
    justify-content: flex-start;
    border-radius: 999px 0 0 999px;
  }

  .chip-half-later {
    right: 0;
    justify-content: flex-end;
    border-radius: 0 999px 999px 0;
  }

  .chip-half:disabled {
    cursor: default;
  }

  .chip-half:disabled :global(svg) {
    opacity: 0.35;
  }

  .chip-half:hover:not(:disabled) {
    background: rgba(0, 0, 0, 0.12);
  }

  .chip-half:focus-visible {
    outline: 2px solid var(--color-text);
    outline-offset: 2px;
  }

  /* Dashed and unfilled, the same way an unconfirmed map marker is drawn:
     provisional, not yet a fact about the patch. */

  .pending-note {
    font-size: 0.68rem;
    opacity: 0.75;
    font-style: italic;
  }

  .empty-hint {
    font-size: 0.8rem;
  }

  .suggest-hint {
    font-size: 0.75rem;
    margin: 0;
  }

  .error-hint {
    color: var(--color-error);
  }
</style>
