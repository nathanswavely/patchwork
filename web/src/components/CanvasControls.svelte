<script>
  /**
   * The canvas's bottom-right corner over the quilt and the map: the
   * Quilt/Map view switcher (docs/adr/074) and the canvas zoom.
   */
  import { navigate } from '../stores/router.svelte.js';
  import { scopedPath, surfaceForRoute } from '../lib/scope.js';
  import { getInstanceModules } from '../stores/quilt.svelte.js';
  import { Minus, Plus } from 'phosphor-svelte';
  import { hasCanvasZoom, canZoomIn, canZoomOut, zoomCanvas } from '../stores/canvasZoom.svelte.js';

  let { isQuiltRoute = false, quiltScope = 'local', routeName = 'home', dockOpen = false } = $props();

  // The canvas view switcher (docs/adr/074). Quilt/Map changes the canvas, so
  // it lives on the canvas — it used to sit in the cards header, which is the
  // list's, and named a choice the list has no stake in.
  let mapEnabled = $derived(getInstanceModules().map !== false);
  let onMapSurface = $derived(surfaceForRoute(routeName) === 'map');

  function handleNav(e, href) {
    e.preventDefault();
    navigate(href);
  }
</script>

<!-- Canvas view switcher (docs/adr/074) and the canvas's zoom, together
     at its bottom-right corner. The zoom holds the corner, since it is
     there with or without a map. On a phone the view choice already rides
     the floating pill, so only the zoom stays, above the filter button. -->
{#if isQuiltRoute}
  <div class="canvas-controls" class:dock-open={dockOpen}>
    {#if mapEnabled}
      <div class="canvas-view" role="group" aria-label="Canvas view">
        <a
          href={scopedPath('quilt', quiltScope)}
          class:active={!onMapSurface}
          aria-current={!onMapSurface ? 'page' : undefined}
          onclick={(e) => handleNav(e, scopedPath('quilt', quiltScope))}
        >Quilt</a>
        <a
          href={scopedPath('map', quiltScope)}
          class:active={onMapSurface}
          aria-current={onMapSurface ? 'page' : undefined}
          onclick={(e) => handleNav(e, scopedPath('map', quiltScope))}
        >Map</a>
      </div>
    {/if}
    {#if hasCanvasZoom()}
      <div class="canvas-zoom" role="group" aria-label="Zoom">
        <button
          onclick={() => zoomCanvas(-1)}
          disabled={!canZoomOut()}
          title="Zoom out"
          aria-label="Zoom out"
        ><Minus size={14} weight="bold" /></button>
        <button
          onclick={() => zoomCanvas(1)}
          disabled={!canZoomIn()}
          title="Zoom in"
          aria-label="Zoom in"
        ><Plus size={14} weight="bold" /></button>
      </div>
    {/if}
  </div>
{/if}

<style>
  /* Canvas chrome on the same floating layer: the canvas's bottom-right
     corner, against the cards pane's edge. It stands above the attribution
     strip's line (24px tall at the window's foot) at every width, not only
     when the pane is put away: the strip is a run of text and outgrows the
     pane on a narrow window, and a switch that hopped when the pane moved
     would be one more thing to find again. */
  .canvas-controls {
    position: fixed;
    right: calc(var(--pw-cards-pane-w, 45%) + 16px);
    bottom: 36px;
    z-index: 20;
    display: flex;
    gap: 8px;
  }

  /* The switch and the zoom wear one glass pill each, as tall as the
     filter chips at the canvas's top edge (app.css). */
  .canvas-view,
  .canvas-zoom {
    display: flex;
    height: var(--pw-canvas-control-h);
    gap: 3px;
    padding: 3px;
    border-radius: 999px;
    background: var(--color-glass);
    backdrop-filter: blur(12px) saturate(1.2);
    -webkit-backdrop-filter: blur(12px) saturate(1.2);
    box-shadow: 0 2px 12px var(--color-shadow);
  }

  .canvas-view a {
    display: flex;
    align-items: center;
    padding: 0 12px;
    border-radius: 999px;
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-text-muted);
    text-decoration: none;
    transition: background 150ms ease, color 150ms ease;
  }

  .canvas-view a:hover {
    color: var(--color-text);
  }

  .canvas-view a.active {
    background: var(--color-surface);
    color: var(--color-text);
    box-shadow: 0 1px 3px var(--color-shadow);
  }

  /* Round, as tall as a switch option, so the two pills share a line. */
  .canvas-zoom button {
    display: flex;
    align-items: center;
    justify-content: center;
    aspect-ratio: 1;
    padding: 0;
    border: none;
    border-radius: 999px;
    background: none;
    color: var(--color-text-muted);
    cursor: pointer;
    transition: background 150ms ease, color 150ms ease;
  }

  .canvas-zoom button:hover:not(:disabled) {
    background: var(--color-surface);
    color: var(--color-text);
  }

  .canvas-zoom button:disabled {
    opacity: 0.4;
    cursor: default;
  }

  @media (max-width: 768px) {
    /* Only the zoom, stood on its side above the filter button, in the
       button's width and ground. The filter sheet (z-index 56) opens over
       it, and a docked profile puts it away with the rest of the row. */
    .canvas-controls {
      right: 12px;
      bottom: calc(var(--pw-canvas-chrome-bottom) + 44px);
    }

    .canvas-controls.dock-open,
    .canvas-view {
      display: none;
    }

    /* Plus on top, the way a vertical zoom reads. Each button fills the
       36px width, the filter button's size, rather than the desktop's
       26px. */
    .canvas-zoom {
      flex-direction: column-reverse;
      width: 36px;
      height: auto;
      padding: 0;
      gap: 0;
      border: 1px solid color-mix(in srgb, var(--color-text-muted) 45%, transparent);
      background: var(--color-surface);
      backdrop-filter: none;
      -webkit-backdrop-filter: none;
      box-shadow: none;
    }
  }
</style>
