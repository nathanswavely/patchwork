<script>
  import { FrameCorners, SidebarSimple, Plus } from 'phosphor-svelte';
  import { navigate } from '../stores/router.svelte.js';
  import { identityColorForPatch } from '../lib/quiltTheme.js';
  import { motifComponentForPatch } from '../lib/patchIcons.js';
  import { remoteHost } from '../lib/socialHomeList.js';
  import { OPEN_SQUARE_HREF } from '../lib/openSquare.js';
  import {
    getSubmissionsEnabled,
    getNotFollowingOnly,
    getListOrder,
    setListOrder,
    getInViewOnly,
    toggleInViewOnly,
  } from '../stores/quilt.svelte.js';
  import ChipSelect from './ChipSelect.svelte';
  import PatchTile from './PatchTile.svelte';
  import SocialHomeCardCorner from './SocialHomeCardCorner.svelte';
  import SocialHomeEmptyState from './SocialHomeEmptyState.svelte';

  let {
    quiltScope,
    routeName,
    loading,
    sorted,
    ordered,
    filtered,
    resultCount,
    lensAvailable,
    inViewActive,
    notFollowingAvailable,
    notFollowingActive,
    pressNotFollowing,
    paneButtonLabel,
    paneButtonPress,
    listDimmed,
    previewing,
    hoveredCardId = $bindable(null),
    hasPointer,
    preview,
    handlePatchCardClick,
    showOpenCard,
    setStanding,
  } = $props();
</script>

<!-- The card, in the one home it has (CONTEXT.md "Patch card"): the cards
     pane, which on a phone is the list view filling the screen. Its docked
     home retired with docs/adr/094 — a surface hands back the patch's own
     profile now, so a card standing alone at the foot of a canvas, naming
     the tap that would open the patch, has nothing left to be.
     A snippet rather than a component so the card keeps reaching this
     page's state directly instead of having eight callbacks threaded
     through it. -->
{#snippet patchCard(patch)}
          {@const Motif = motifComponentForPatch(patch)}
          <div
            class="patch-card"
            class:previewing={previewing === patch.id}
            data-patch-id={patch.id}
            onclick={() => handlePatchCardClick(patch)}
            onmouseenter={() => { if (hasPointer) { preview(patch); hoveredCardId = patch.id; } }}
            onmouseleave={() => { if (hasPointer) { preview(null); hoveredCardId = null; } }}
            role="button"
            tabindex="0"
          >
            <div class="card-image" style="background: {identityColorForPatch(patch)}">
              <PatchTile {patch} />
              <!-- The patch's state in a word, where the quilt's name badge
                   says it with a dashed outline (CONTEXT.md "Unclaimed
                   outline"). The right corner is the role/follow chip's. -->
              {#if patch.is_unclaimed}
                <span class="card-unclaimed-chip">Unclaimed</span>
              {/if}
              {#if patch._source}
                <span class="card-source-chip" title="On {remoteHost(patch._source)}">
                  {remoteHost(patch._source)}
                </span>
              {/if}
              <SocialHomeCardCorner {patch} {setStanding} />
            </div>
            <div class="card-body">
              <h3 class="card-title">
                <span class="card-motif" style="background: {identityColorForPatch(patch)}" aria-hidden="true">
                  <Motif size={12} weight="fill" color="#fff" />
                </span>
                {patch.name}
              </h3>
              <!-- A card says what is coming up, the figure the profile it
                   opens states. A remote patch comes from a cross-quilt
                   snapshot that carries only the all-time event_count, so
                   it keeps the plain word "events": the two are never
                   labelled with each other's word (CONTEXT.md
                   "Upcoming events"). -->
              <p class="card-stats">{patch.is_unclaimed ? `${patch.follower_count || 0} follower${patch.follower_count === 1 ? '' : 's'}` : `${patch.member_count || 0} member${patch.member_count === 1 ? '' : 's'}`}{' · '}{#if patch.upcoming_event_count !== undefined}{patch.upcoming_event_count} upcoming event{patch.upcoming_event_count === 1 ? '' : 's'}{:else}{patch.event_count || 0} event{patch.event_count === 1 ? '' : 's'}{/if}</p>
              <!-- The patch's tags in its admins' order (docs/adr/021), as
                   many whole ones as fit on one line: the row wraps and is
                   one line tall, so a tag that would not fit drops out with
                   its separator rather than being cut mid-word. Plain text,
                   not chips: the card is one tap target, and filtering is
                   the profile's to offer. Approved tags only — the tree
                   never sends a suggested one (docs/adr/114). -->
              {#if patch.tags?.length}
                <p class="card-tags">{#each patch.tags as tag (tag)}<span class="card-tag">{tag}</span>{/each}</p>
              {/if}
              {#if patch.description}
                <p class="card-desc">{patch.description}</p>
              {/if}
              <!-- Declared by the patch's admins
                   (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
                   decision 6). The card wears it; the quilt tile does not. -->
              {#if patch.ai_work === true}
                <p class="card-ai">
                  <span class="lt-pill" title="This patch's admins say its work relies heavily on AI.">AI work</span>
                </p>
              {/if}
            </div>
          </div>
{/snippet}

<!-- One glass card for the whole list: the header and the scrolling
     cards share a single surface with the docked profile's margins, so
     the quilt shows through one calm pane rather than around every card.
     The header used to be its own floating card over loose cards, and
     at desktop width the quilt behind, the header edge and forty card
     edges all competed. -->
<div class="cards-panel pw-canvas-card">
  <!-- The list's header carries only the list's own controls
       (docs/adr/074). The Quilt/Map switch used to sit here and now lives
       on the canvas, which is the thing it changes. -->
  <div class="cards-header">
    <h2>Patches</h2>
    <span class="cards-count">
      {#if inViewActive}{resultCount} of {ordered.length} in view{:else}{resultCount} results{/if}
    </span>
    <div class="list-controls">
      {#if lensAvailable}
        <button
          class="list-control"
          class:active={getInViewOnly()}
          aria-pressed={getInViewOnly()}
          onclick={toggleInViewOnly}
          title={getInViewOnly()
            ? 'Showing only the patches in view. Click to show the whole quilt.'
            : 'Show only the patches in view'}
        >
          <FrameCorners size={14} weight="bold" />
          In view
        </button>
      {/if}
      {#if notFollowingAvailable}
        <button
          class="list-control sheet-on-phone"
          class:active={getNotFollowingOnly()}
          aria-pressed={getNotFollowingOnly()}
          onclick={pressNotFollowing}
          title={getNotFollowingOnly()
            ? 'Hiding the patches you follow, belong to or run. Click to show every patch.'
            : 'Hide the patches you already follow, belong to or run'}
        >
          Not following yet
        </button>
      {/if}
      <ChipSelect label="Order patches" minWidth="11em" value={getListOrder()} onchange={setListOrder}>
        <option value="quilt">Quilt order</option>
        <option value="recent">Recently added</option>
        <option value="alpha">A→Z</option>
      </ChipSelect>
    </div>
    <!-- The show/hide control (docs/adr/111, amended 2026-09-20): at the
         end of the card's own header row while the list is there, on the
         edge it puts the card away toward. Hidden, the card is gone with
         it, so the canvas copy below takes over at the window's edge. -->
    <button
      class="pane-toggle in-card"
      onclick={paneButtonPress}
      title={paneButtonLabel}
      aria-label={paneButtonLabel}
      aria-pressed="true"
    >
      <SidebarSimple size={20} weight="fill" />
    </button>
  </div>

  <div class="cards-scroll lt-scroll-thin">
    {#if loading}
      <div class="cards-loading">
        {#each Array(6) as _}
          <div class="card-skeleton">
            <div class="skel-image"></div>
            <div class="skel-text"></div>
            <div class="skel-text short"></div>
          </div>
        {/each}
      </div>
    {:else if filtered.length === 0}
      <SocialHomeEmptyState
        {notFollowingActive}
        {sorted}
        {ordered}
        {inViewActive}
        {quiltScope}
        {routeName}
        {pressNotFollowing}
      />
    {:else}
      <div class="cards-grid" class:dimmed={listDimmed}>
        {#each filtered as patch (patch.id)}
          {@render patchCard(patch)}
        {/each}
        {#if showOpenCard}
          <a
            class="patch-card open-card"
            href={OPEN_SQUARE_HREF}
            onclick={(e) => { e.preventDefault(); navigate(OPEN_SQUARE_HREF); }}
          >
            <div class="card-image open-card-image" aria-hidden="true">
              <Plus size={24} weight="bold" />
            </div>
            <div class="card-body">
              <h3 class="card-title">Find more patches</h3>
              <p class="card-stats">Your quilt fills in as you follow and join.</p>
            </div>
          </a>
        {/if}
      </div>
      {#if getSubmissionsEnabled()}
        <div class="cards-footer">
          <a href="/submit" class="suggest-link" onclick={(e) => { e.preventDefault(); navigate('/submit'); }}>Know a group that's missing? Suggest a patch</a>
        </div>
      {/if}
    {/if}
  </div>
</div>

<style>
  /* The list is one card, full height. The same margins, edge and shadow as
     the docked profile that takes this slot (DockedProfile's .dock.panel),
     so the two things that can occupy the pane are the same shape. The
     backdrop is the rail panel's recipe, not --color-glass: at 0.92 alpha a
     card this size is a wall, and the point of a card over the quilt is
     that the quilt is still there behind it. Blur keeps the tiles' colour
     and drops their labels, so nothing behind competes with the list. */
  .cards-panel {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    /* No top margin: the pane's own padding already ends at 56px, which is
       where the rail's card starts on the other side (SocialShell's
       .sidebar-rail.quilt-mode). The bar paints no edge on this route, so
       the two cards hang from the same line with nothing between. */
    margin: 0 16px 16px;
    /* Its glass is .pw-canvas-card (app.css), shared with the filter
       chips' open card. The corners clip the scroll area, so the cards
       slide under the header's edge rather than past the panel's rounded
       corners. */
    overflow: hidden;
  }

  /* The header has to survive the one-column stop (docs/adr/111), where it
     has roughly half the width it was drawn at. It wraps onto a second row
     rather than squeezing: unwrapped, the count broke mid-phrase ("37 /
     results"), "In view" broke across two lines, and the width control
     itself was pushed off the end — a control that cannot be reached at one
     of its own stops. `margin-left: auto` on the group keeps it right-
     aligned on whichever row it lands on.

     A row of the panel, not a card of its own: one edge below it separates
     it from the scrolling cards. The show/hide control ends the row, on the
     edge it puts the card away toward, so the right padding is the button's
     own breathing room rather than the text's. */
  .cards-header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    row-gap: 6px;
    gap: 8px;
    padding: 8px 8px 8px 14px;
    border-bottom: 1px solid var(--color-border);
    flex-shrink: 0;
  }

  /* In the card: the bar's sidebar toggle, mirrored — no chip, no glass, a
     hover wash on the surface it already sits on. Centred on the row rather
     than on the text baseline, which an icon has none of. */
  .pane-toggle.in-card {
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0;
    border: none;
    cursor: pointer;
    position: static;
    align-self: center;
    width: 32px;
    height: 32px;
    border-radius: var(--radius);
    background: none;
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
    box-shadow: none;
    color: var(--color-text-muted);
    transition: color 150ms ease;
  }

  .pane-toggle :global(svg) {
    transform: scaleX(-1);
  }

  .pane-toggle.in-card:hover {
    background: var(--color-overlay);
    color: var(--color-text);
  }

  @media (prefers-reduced-motion: reduce) {
    .pane-toggle {
      transition: none;
    }
  }

  .cards-header h2 {
    font-size: 1.1rem;
    font-weight: 700;
  }

  .cards-count {
    font-size: 0.8rem;
    color: var(--color-text-muted);
    white-space: nowrap;
  }

  /* The list's own controls (docs/adr/074) — both change the list, so both
     live on it. */
  .list-controls {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .list-control {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: var(--chip-pad-y, 4px) var(--chip-pad-x, 10px);
    border: 1px solid var(--color-border);
    border-radius: 999px;
    background-color: transparent;
    font-family: inherit;
    font-size: var(--chip-font, 0.75rem);
    font-weight: 600;
    color: var(--color-text-muted);
    white-space: nowrap;
    cursor: pointer;
    transition: background 150ms ease, color 150ms ease, border-color 150ms ease;
  }

  .list-control:hover {
    color: var(--color-text);
    border-color: var(--color-primary);
  }

  .list-control.active {
    background: var(--color-primary);
    border-color: var(--color-primary);
    color: var(--color-btn-on-primary);
  }

  .cards-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 12px 14px;
  }

  /* ================================================================
     PATCH CARDS
     ================================================================ */
  .cards-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 12px;
  }

  .patch-card {
    display: flex;
    flex-direction: column;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    overflow: hidden;
    cursor: pointer;
    background: var(--color-surface);
    text-align: left;
    box-shadow: 0 2px 10px var(--color-shadow);
    transition: box-shadow 150ms ease, border-color 150ms ease, opacity 150ms ease;
    padding: 0;
  }

  /* The previewed card, whether the pointer is on it or on its tile. Lift
     only — nothing that changes the card's size, or the list would reflow
     under a pointer that is merely passing over the quilt. The emphasis is
     what happens to the *other* cards, below. */
  .patch-card.previewing {
    box-shadow: 0 4px 16px var(--color-shadow);
  }

  /* Pointed at from the quilt or the map, every other card fades — the
     list's own version of the quilt's hover dim (docs/adr/112), and the
     same strength: the quilt's scrim is 62% of the background, so the card
     keeps 38%. Opacity rather than a scrim because the cards are opaque
     surfaces over glass, and fading one toward the glass is what a scrim of
     the panel's own colour would do anyway. The transition is the whole
     smoothing: crossing tile to tile keeps the list dimmed and moves the lit
     card, and the 150ms swallows the empty instant between one tile's leave
     and the next one's enter. */
  .cards-grid.dimmed .patch-card:not(.previewing) {
    opacity: 0.38;
  }

  .patch-card:hover {
    border-color: var(--color-primary);
    box-shadow: 0 4px 16px var(--color-shadow);
  }

  /* The open square's card: unsewn, like the square on the quilt — no
     fabric, a basting line, and the same tokens so it holds in both themes. */
  .open-card {
    color: inherit;
    text-decoration: none;
    border-style: dashed;
    box-shadow: none;
  }
  .open-card-image {
    color: var(--color-text-muted);
    background: color-mix(in srgb, var(--color-surface) 60%, var(--color-bg));
    transition: color 150ms ease;
  }
  .open-card:hover .open-card-image,
  .open-card:focus-visible .open-card-image {
    color: var(--color-primary);
  }

  .card-image {
    height: 100px;
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  /* Unclaimed chip: the word itself, in the source chip's glass, so a card
     says a patch's state where a phone can read it. */
  .card-unclaimed-chip {
    position: absolute;
    top: 8px;
    left: 8px;
    background: var(--color-glass);
    color: var(--color-text);
    font-size: 0.68rem;
    font-weight: 700;
    padding: 2px 8px;
    border-radius: 999px;
  }

  /* Source chip: which quilt a remote patch lives on (docs/adr/024). */
  .card-source-chip {
    position: absolute;
    bottom: 8px;
    left: 8px;
    background: var(--color-glass);
    color: var(--color-text);
    font-size: 0.68rem;
    font-weight: 700;
    padding: 2px 8px;
    border-radius: 999px;
    max-width: 70%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .card-body {
    padding: 10px 12px;
  }

  .card-motif {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    flex-shrink: 0;
    vertical-align: -4px;
    margin-right: 4px;
  }

  .card-title {
    font-size: 0.9rem;
    font-weight: 700;
    color: var(--color-text);
    margin-bottom: 2px;
  }

  .card-stats {
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--color-text);
    margin-bottom: 4px;
  }

  .card-ai {
    margin-top: 0.3rem;
  }

  .card-tags {
    display: flex;
    flex-wrap: wrap;
    overflow: hidden;
    height: 1.4em;
    line-height: 1.4;
    font-size: 0.72rem;
    color: var(--color-text-muted);
    margin-bottom: 4px;
  }

  .card-tag {
    white-space: nowrap;
  }

  /* The separator belongs to the tag after it, so a tag that wraps out of
     sight takes its dot with it and the line never ends on one. */
  .card-tag + .card-tag::before {
    content: '·';
    padding: 0 0.35em;
  }

  /* A first tag longer than the card is the one case that cannot drop out. */
  .card-tag:first-child {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .card-desc {
    font-size: 0.75rem;
    color: var(--color-text-muted);
    line-height: 1.4;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  /* Skeletons */
  .cards-loading {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 12px;
  }

  .card-skeleton {
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    overflow: hidden;
    background: var(--color-surface);
  }

  .skel-image {
    height: 100px;
    background: var(--color-overlay);
  }

  .skel-text {
    height: 14px;
    margin: 10px 12px 0;
    background: var(--color-overlay);
    border-radius: 4px;
  }

  .skel-text.short {
    width: 60%;
    margin-bottom: 10px;
  }

  .cards-footer {
    text-align: center;
    padding: 1rem 0 0.5rem;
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

  /* ================================================================
     TABLET — side-by-side, 1-col cards
     ================================================================ */
  @media (max-width: 1024px) {
    .cards-grid {
      grid-template-columns: 1fr;
    }

    .cards-loading {
      grid-template-columns: 1fr;
    }
  }

  @media (max-width: 768px) {
    .pane-toggle {
      display: none;
    }

    /* The list's header stays on a phone: the order is the list's own
       control and the count is how a filter reports what it did. It scrolls
       away with the cards, as the Events page's heading and filters do, so
       the panel is the scroller here and not the cards under a pinned
       header. Every chip in the row is one size, a thumb's height
       (ChipSelect reads the same three properties). */
    .cards-scroll {
      flex: none;
      overflow: visible;
      padding: 4px 16px calc(124px + env(safe-area-inset-bottom, 0px));
    }

    .cards-header {
      align-items: center;
      padding: 4px 16px 8px;
      border-bottom: none;
    }

    /* In the filter sheet here (ShellSheets), not in the header. */
    .sheet-on-phone {
      display: none;
    }

    .list-controls {
      --chip-pad-y: 7px;
      --chip-pad-x: 12px;
      --chip-font: 0.8rem;
    }

    /* The list fills the screen here and the pane is opaque already, so
       the card dissolves: no edge, no inset, nothing to see through. */
    .cards-panel {
      overflow-y: auto;
      margin: 0;
      border: none;
      border-radius: 0;
      background: none;
      backdrop-filter: none;
      -webkit-backdrop-filter: none;
      box-shadow: none;
    }
  }
</style>
