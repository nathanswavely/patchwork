<script>
  /**
   * The phone's floating canvas chrome over the quilt and the map: the
   * Label's info button and summary sheet (docs/adr/023) and the filter
   * button and sheet (docs/adr/033).
   */
  import { navigate, getPath } from '../stores/router.svelte.js';
  import { replayWalkthrough } from '../lib/quiltWalkthrough.svelte.js';
  import {
    getInstanceName, getActiveFilterCount, getSheetLensCount,
    getNotFollowingInSheet, getNotFollowingOnly, toggleNotFollowingOnly,
  } from '../stores/quilt.svelte.js';
  import { FunnelSimple, Info } from 'phosphor-svelte';
  import FilterChips from './FilterChips.svelte';
  import { getLabel, loadLabel } from '../stores/label.svelte.js';

  let { isQuiltRoute = false, dockOpen = false, filterSheetOpen = $bindable(false) } = $props();

  // The Label's mobile affordance (docs/adr/023): the quilt view has no
  // scroll end for a footer and the rail owns the bottom edge, so a small
  // info button opens a summary sheet instead.
  let labelSheetOpen = $state(false);
  let label = $derived(getLabel());
  $effect(() => { loadLabel(); });
  $effect(() => {
    // Leaving the quilt view closes the sheet.
    if (!isQuiltRoute) labelSheetOpen = false;
  });

  // The walkthrough is the quilt's, so from the map or the list it goes
  // to the quilt first.
  function showWalkthrough() {
    labelSheetOpen = false;
    replayWalkthrough();
    if (getPath() !== '/' && getPath() !== '/my') navigate('/');
  }

  // Mobile canvas filter sheet (docs/adr/033): open-while-using, dismissed
  // when done — never a preference, unlike the chips' collapse state.
  $effect(() => {
    // Leaving the canvas closes the sheet, like the label sheet.
    if (!isQuiltRoute) filterSheetOpen = false;
  });

  // The badge counts the tag filter and, on the List view, the list's own
  // lens, which is in this sheet on a phone.
  let badge = $derived(getActiveFilterCount() + getSheetLensCount());
</script>

<!-- Mobile only, quilt/map only: the Label's info button. It floats over
     the quilt/map viewport at the bottom-left corner, on the same row as
     the Quilt/Map/List pill — chrome belonging to the canvas, not a
     peer of the nav items in the bottom bar (docs/adr/024).
     Hidden above 768px, where the desktop attribution strip exists. -->
{#if isQuiltRoute && label?.published && !dockOpen}
  <button
    class="quilt-info-fab"
    class:active={labelSheetOpen}
    onclick={() => { labelSheetOpen = !labelSheetOpen; }}
    title="The Label"
    aria-label="About this quilt"
  >
    <Info size={20} weight="duotone" />
  </button>
{/if}

<!-- Mobile only, quilt/map only: the filter FAB, opposite the info button
     on the right — same floating row as the view pill. Its badge is the
     filter's mobile announcement (docs/adr/033). -->
{#if isQuiltRoute && !dockOpen}
  <button
    class="filter-fab"
    class:active={filterSheetOpen}
    onclick={() => { filterSheetOpen = !filterSheetOpen; }}
    title="Filter"
    aria-label="Filter{badge > 0 ? `, ${badge} active` : ''}"
    aria-expanded={filterSheetOpen}
  >
    <FunnelSimple size={16} weight="bold" />
    {#if badge > 0}
      <span class="lt-count lt-count-corner lt-tone-primary filter-fab-badge">{badge}</span>
    {/if}
  </button>
{/if}

<!-- The filter sheet: chips over the canvas, just above the nav row.
     Open-while-using — the collapse preference never governs a sheet. -->
{#if filterSheetOpen && isQuiltRoute && !dockOpen}
  <div class="filter-sheet">
    <!-- The list's lens, on the List view only (stores/quilt.svelte.js). -->
    {#if getNotFollowingInSheet()}
      <div class="sheet-lenses">
        <button class="lt-chip" aria-pressed={getNotFollowingOnly()} onclick={toggleNotFollowingOnly}>
          Not following yet
        </button>
      </div>
    {/if}
    <FilterChips variant="sheet" />
  </div>
{/if}

<!-- The Label's mobile summary sheet (docs/adr/023) -->
{#if labelSheetOpen && label?.published && !dockOpen}
  <div class="label-sheet">
    <div class="label-sheet-head">
      <strong>{getInstanceName()}</strong>
      <button class="label-sheet-close" onclick={() => { labelSheetOpen = false; }} aria-label="Close">✕</button>
    </div>
    <p class="label-sheet-line">
      Stewarded by {(label.stewards || []).map((s) => `@${s.username}`).join(', ')}
    </p>
    <!-- Two ways onward, About first: what this is, then who runs it.
         "About" is the user menu's word for the same page, so the two
         agree. -->
    <div class="label-sheet-links">
      <a
        href="/about"
        class="label-sheet-link"
        onclick={(e) => { e.preventDefault(); labelSheetOpen = false; navigate('/about'); }}
      >
        About
      </a>
      <button class="label-sheet-link" onclick={showWalkthrough}>How the quilt works</button>
      <a
        href="/label"
        class="label-sheet-link"
        onclick={(e) => { e.preventDefault(); labelSheetOpen = false; navigate('/label'); }}
      >
        Read the Label &rarr;
      </a>
    </div>
  </div>
{/if}

<style>
  /* The FAB and sheet are the mobile canvas home — hidden on desktop. */
  .filter-fab {
    display: none;
  }
  .filter-sheet {
    display: none;
  }

  /* The Label's info button and sheet are mobile-only (docs/adr/023):
     desktop already has the attribution strip over the quilt. Deliberate —
     do not "fix" this into showing on desktop. */
  .quilt-info-fab {
    display: none;
  }
  .label-sheet {
    display: none;
  }

  @media (max-width: 768px) {
    /* Filter FAB: opposite the info button, same floating row as the view
       pill — canvas chrome, right where the thumb lives. */
    /* Styled like the desktop chips-toggle — an outlined circle, not the
       glass-highlight treatment the info button wears. */
    .filter-fab {
      display: flex;
      align-items: center;
      justify-content: center;
      position: fixed;
      right: 12px;
      bottom: var(--pw-canvas-chrome-bottom);
      z-index: 20; /* same floating layer as the view pill and info button */
      width: 36px;
      height: 36px;
      padding: 0;
      /* Mixed from text-muted, not --color-border: the dark theme's border
         color disappears against the dark canvas, and a floating circle
         with no visible edge reads as a smudge. */
      border: 1px solid color-mix(in srgb, var(--color-text-muted) 45%, transparent);
      border-radius: 999px;
      background: var(--color-surface);
      color: var(--color-text-muted);
      cursor: pointer;
      transition: border-color 150ms ease, color 150ms ease;
    }

    .filter-fab.active,
    .filter-fab:hover {
      border-color: var(--color-primary);
      color: var(--color-text);
    }

    .filter-fab-badge {
      top: -4px;
      right: -4px;
    }

    /* The filter sheet: rises from the FAB, clearing the floating row so
       its toggle stays visible — the label sheet's geometry. */
    /* A column with a bounded height: the find field stays put and only the
       tag list inside it scrolls (FilterChips' sheet, TagFinder). */
    .filter-sheet {
      display: flex;
      flex-direction: column;
      position: fixed;
      left: 8px;
      right: 8px;
      /* Clear of the floating canvas row (a 36px button plus its 8px gap)
         so the toggle that opened this sheet stays visible. */
      bottom: calc(var(--pw-canvas-chrome-bottom) + 44px);
      z-index: 56; /* just above the rail (55), under the bar (60) */
      background: var(--color-surface);
      border: 1px solid var(--color-border);
      border-radius: 12px;
      box-shadow: 0 8px 24px var(--color-shadow);
      padding: 14px 16px 0;
      max-height: 45vh;
      overflow: hidden;
    }

    /* The bottom padding is inside whatever ends the sheet, so the tag
       list scrolls to the sheet's own edge. On the sheet it left a band
       under the list that cut the last row short of it. Written as
       padding-block-end: mobile-nav-clearance.test.js allows the shell one
       padding-bottom, the page's reserve for the bottom bar, and this is
       the inside of a sheet. */
    .filter-sheet :global(.finder > :last-child) {
      padding-block-end: 14px;
    }

    .sheet-lenses {
      flex-shrink: 0;
      margin-bottom: 10px;
    }

    /* Liquid Textile's hover colour outranks its pressed one, and on a
       touch screen hover stays after the tap that pressed the chip. */
    .sheet-lenses .lt-chip[aria-pressed="true"] {
      color: var(--color-btn-on-primary);
    }

    /* Mobile: the info button floats inside the quilt/map viewport at the
       bottom-left, level with the Quilt/Map/List pill — canvas chrome, not
       a nav item (docs/adr/024). Glass like the pill so it reads as the
       same floating layer. */
    .quilt-info-fab {
      display: flex;
      align-items: center;
      justify-content: center;
      position: fixed;
      left: 12px;
      bottom: var(--pw-canvas-chrome-bottom);
      z-index: 20; /* same floating layer as the view pill, under the rail (55) */
      width: 36px;
      height: 36px;
      padding: 0;
      border: none;
      border-radius: 999px;
      background: var(--color-glass);
      backdrop-filter: blur(16px);
      -webkit-backdrop-filter: blur(16px);
      box-shadow: 0 2px 12px var(--color-shadow);
      color: var(--color-text);
      opacity: 0.85;
      cursor: pointer;
    }
    .quilt-info-fab.active,
    .quilt-info-fab:hover {
      opacity: 1;
    }

    /* The Label's summary sheet: rises from the info button, clearing the
       floating row (button + view pill) so its toggle stays visible. */
    .label-sheet {
      display: block;
      position: fixed;
      left: 8px;
      right: 8px;
      /* Clear of the floating canvas row (a 36px button plus its 8px gap)
         so the toggle that opened this sheet stays visible. */
      bottom: calc(var(--pw-canvas-chrome-bottom) + 44px);
      z-index: 56; /* just above the rail (55), under the bar (60) */
      background: var(--color-surface);
      border: 1px solid var(--color-border);
      border-radius: 12px;
      box-shadow: 0 8px 24px var(--color-shadow);
      padding: 14px 16px;
    }
    .label-sheet-head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      margin-bottom: 6px;
    }
    .label-sheet-close {
      background: none;
      border: none;
      color: var(--color-text);
      opacity: 0.6;
      cursor: pointer;
      padding: 2px 6px;
    }
    .label-sheet-line {
      margin: 0 0 4px;
      font-size: 0.85rem;
    }
    /* Two links side by side, each a full thumb's height and at least
       half the row apart, so neither is hit for the other at 360px. */
    .label-sheet-links {
      display: flex;
      flex-wrap: wrap;
      gap: 4px 24px;
      margin-top: 4px;
    }
    .label-sheet-link {
      display: inline-flex;
      align-items: center;
      min-height: var(--lt-target);
      font-size: 0.85rem;
      font-weight: 600;
      color: var(--color-primary);
      text-decoration: none;
      padding: 0;
      border: none;
      background: none;
      font-family: inherit;
      cursor: pointer;
    }
  }
</style>
