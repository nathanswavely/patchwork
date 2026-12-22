<script>
  import { Check } from 'phosphor-svelte';
  import { getRankedTags, getTagCounts } from '../stores/quilt.svelte.js';
  import { colorForTag, textOnColor } from '../lib/quiltTheme.js';

  let {
    selectedInterests,
    onToggleInterest,
    onShowPatches,
    onShowEverything,
  } = $props();

  // --- The question ---
  // The shortlist is the instance's most-worn tags (docs/adr/075). Never a
  // baked-in vocabulary: a disc golf quilt surfaces its own.
  const SHORTLIST_SIZE = 8;
  let rankedTags = $derived(getRankedTags());
  // How many patches wear each tag, whole-quilt and public — the same number
  // the ranking is built from, said out loud. docs/adr/022 refused these on
  // the filter chips and still does: those narrow scoped surfaces and the
  // events list, where a whole-quilt patch count is a different quantity.
  // The question is the one place it is simply true — no scope, no lens, and
  // the person is choosing rather than narrowing.
  let tagCounts = $derived(getTagCounts());
  let shortlist = $derived(rankedTags.slice(0, SHORTLIST_SIZE));
  let remainingTags = $derived(rankedTags.slice(SHORTLIST_SIZE));
  let showAllTags = $state(false);
  let visibleTags = $derived(showAllTags ? rankedTags : shortlist);
</script>

<div class="panel">
  <h1>What are you interested in?</h1>
  <p class="subtitle">
    Choose a few to see matching patches.
  </p>

  <div class="tag-grid">
    {#each visibleTags as tag (tag)}
      <button
        class="tag-chip lt-resin"
        class:selected={selectedInterests.has(tag)}
        style="--lt-resin-color: {colorForTag(tag)}; {selectedInterests.has(tag) ? `background: ${colorForTag(tag)}; border-color: ${colorForTag(tag)}; color: ${textOnColor(colorForTag(tag))};` : `border-color: ${colorForTag(tag)}40;`}"
        aria-pressed={selectedInterests.has(tag)}
        onclick={() => onToggleInterest(tag)}
      >
        {#if selectedInterests.has(tag)}
          <Check size={14} weight="bold" />
        {/if}
        {tag}
        <span class="tag-count">{tagCounts[tag] || 0}</span>
      </button>
    {/each}
  </div>

  {#if !showAllTags && remainingTags.length > 0}
    <button class="show-all-link" onclick={() => (showAllTags = true)}>
      Show all tags ({remainingTags.length} more)
    </button>
  {/if}

  {#if selectedInterests.size > 0}
    <p class="counter">{selectedInterests.size} selected</p>
  {/if}

  <div class="bottom-bar">
    <button
      class="lt-btn cta-btn"
      class:lt-btn-primary={selectedInterests.size > 0}
      class:lt-btn-secondary={selectedInterests.size === 0}
      onclick={onShowPatches}
    >
      {selectedInterests.size > 0 ? 'Show me patches' : 'Pick at least one'}
    </button>
    <button
      class="skip-link"
      onclick={onShowEverything}
    >
      Show me everything instead
    </button>
  </div>
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
  }

  h1 {
    font-size: 1.5rem;
    margin-bottom: 0.5rem;
  }

  .subtitle {
    font-size: 0.9rem;
    color: var(--color-text-muted);
    margin-bottom: 1.5rem;
    line-height: 1.5;
  }

  .tag-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 0.5rem;
    margin-bottom: 1rem;
  }

  .tag-chip {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.4rem;
    padding: 0.7rem 0.8rem;
    font-size: 0.88rem;
    font-weight: 500;
    border: 1.5px solid;
    border-radius: 6px;
    cursor: pointer;
    transition: all 150ms ease;
    color: var(--color-text);
    /* The tag's own color, tinted into the chip's ground. Liquid Textile's
       resin tints its background too, but this rule sets the background
       and wins, so the tint is made here: 35% in light, 25% in dark, the
       strength the old blended resin had. A picked chip sets its solid
       color inline. */
    --tag-tint: 35%;
    background: color-mix(in srgb, var(--lt-resin-color, transparent) var(--tag-tint), var(--color-surface));
    min-height: 44px;
  }
  :global([data-theme="dark"]) .tag-chip { --tag-tint: 25%; }

  .tag-chip:hover {
    border-color: var(--lt-resin-color, var(--color-border));
  }

  /* Subdued: the tag is the choice, the count is a fact about it. */
  .tag-count {
    font-size: 0.72rem;
    font-weight: 600;
    opacity: 0.65;
    font-variant-numeric: tabular-nums;
  }

  .show-all-link {
    border: none;
    background: none;
    font-size: 0.82rem;
    color: var(--color-primary);
    cursor: pointer;
    padding: 0.5rem 0;
    text-align: left;
    align-self: flex-start;
  }

  .show-all-link:hover {
    text-decoration: underline;
  }

  .counter {
    font-size: 0.82rem;
    color: var(--color-text-muted);
    font-weight: 500;
    margin-bottom: 0.75rem;
  }

  .cta-btn {
    width: 100%;
    padding: 0.75rem;
    font-size: 0.95rem;
  }

  .skip-link {
    border: none;
    background: none;
    font-size: 0.8rem;
    color: var(--color-text-muted);
    cursor: pointer;
    padding: 0.75rem 0;
    text-align: center;
    width: 100%;
  }

  .skip-link:hover {
    color: var(--color-primary);
  }

  .bottom-bar {
    margin-top: 1rem;
    padding-top: 1rem;
    border-top: 1px solid var(--color-border);
  }

  @media (min-width: 641px) {
    .tag-grid {
      grid-template-columns: repeat(3, 1fr);
    }
  }
</style>
