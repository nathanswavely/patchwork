<script>
  import { onMount, untrack } from 'svelte';
  import * as d3 from 'd3';
  import { Plus } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { canHover } from '../stores/viewport.svelte.js';
  import { ZOOM_MIN, ZOOM_MAX, ZOOM_STEP } from '../lib/quiltTuning.js';
  import { fitInsets } from '../lib/quiltSupport.js';
  import { showsOpenSquare, OPEN_SQUARE_HREF } from '../lib/openSquare.js';
  import { scopedPath } from '../lib/scope.js';
  import { buildRemoteGroups } from '../lib/quiltRegions.js';
  import { blockPageZoom } from '../lib/pageZoom.js';
  import {
    getRemoteFollows, fetchQuiltInfo, colorForQuilt, refreshFollowSnapshot,
  } from '../stores/multiQuilt.svelte.js';
  import { getSubmissionsEnabled, getTagVocabulary } from '../stores/quilt.svelte.js';
  import { getColorMode } from '../stores/colors.svelte.js';
  import { attachCanvasZoom, reportCanvasZoom } from '../stores/canvasZoom.svelte.js';
  import { navigate } from '../stores/router.svelte.js';
  import HomePatchOffer from './HomePatchOffer.svelte';
  import { filterVisibleIds, computeInViewIds, computePaneShiftDx } from '../lib/quilt/camera.js';
  import { createQuiltRuntime } from '../lib/quilt/runtime.js';

  let {
    filterTags = [],
    searchQuery = '',
    selectedPatchSlug = null,
    onPatchClick = () => {},
    myPatchRoles = new Map(),
    quiltScope = 'local',
    insetRight = 0,
    insetTop = 0,
    onClearFilter = () => {},
    onInViewChange = null,
    interactive = true,
    showLabels = true,
    onPatchHover = null,
    onBackgroundClick = null,
    focusPatchId = null,
    onOpenSquareClick = null,
  } = $props();

  function suggestPatch() {
    navigate(`/submit?name=${encodeURIComponent(searchQuery.trim())}`);
  }
  let canSuggest = $derived(!!searchQuery.trim() && getSubmissionsEnabled());

  function wantsOpenSquare() {
    return interactive && !!onOpenSquareClick
      && showsOpenSquare(quiltScope, treeData?.children?.length || 0);
  }

  let containerEl = $state(null);
  let labelsEl = $state(null);
  let treeData = $state(null);
  let affinityData = $state([]);
  let loading = $state(true);
  let error = $state('');
  let placedTiles = $state([]);
  let baseUnit = $state(50);
  let currentTransform = $state(d3.zoomIdentity);
  let canvasOffsetX = $state(0);
  let canvasOffsetY = $state(0);

  let tileMap = new Map();
  let layoutBuilt = false;
  let firstBuild = true;
  let svgSelection = null;
  let zoomBehavior = null;
  let resizeTimer = null;
  let frameSize = null;
  let groupsMeta = null;
  let loadSeq = 0;

  function getContainerSize() {
    if (containerEl) return { vw: containerEl.clientWidth, vh: containerEl.clientHeight };
    return { vw: window.innerWidth, vh: window.innerHeight };
  }

  function getFrameSize() {
    if (!frameSize || !frameSize.vw || !frameSize.vh) frameSize = getContainerSize();
    return frameSize;
  }

  function roleMarkRole(slug) {
    return quiltScope === 'local' ? myPatchRoles.get(slug) : undefined;
  }

  let visibleIds = $derived(filterVisibleIds(treeData?.children, filterTags, searchQuery));

  const runtime = createQuiltRuntime({
    roleMarkRole,
    wantsOpenSquare,
    getContainerSize,
    getFrameSize,
    clearFrameSize: () => { frameSize = null; },
    getContainerEl: () => containerEl,
    getLabelsEl: () => labelsEl,
    getTreeData: () => treeData,
    getAffinityData: () => affinityData,
    getGroupsMeta: () => groupsMeta,
    getPlacedTiles: () => placedTiles,
    setPlacedTiles: (tiles) => { placedTiles = tiles; },
    getBaseUnit: () => baseUnit,
    setBaseUnit: (bu) => { baseUnit = bu; },
    getTransform: () => currentTransform,
    setTransform: (t) => { currentTransform = t; },
    getCanvasOffset: () => ({ x: canvasOffsetX, y: canvasOffsetY }),
    setCanvasOffset: (x, y) => { canvasOffsetX = x; canvasOffsetY = y; },
    getTileMap: () => tileMap,
    setTileMap: (map) => { tileMap = map; },
    getLayoutBuilt: () => layoutBuilt,
    setLayoutBuilt: (v) => { layoutBuilt = v; },
    consumeFirstBuild: () => { const a = firstBuild; firstBuild = false; return a; },
    getSvgSelection: () => svgSelection,
    setSvgSelection: (s) => { svgSelection = s; },
    getZoomBehavior: () => zoomBehavior,
    setZoomBehavior: (z) => { zoomBehavior = z; },
    getInsetRight: () => insetRight,
    getInsetTop: () => insetTop,
    getInteractive: () => interactive,
    getShowLabels: () => showLabels,
    getSelectedSlug: () => selectedPatchSlug,
    getVisibleIds: () => visibleIds,
    getOnPatchClick: () => onPatchClick,
    getOnPatchHover: () => onPatchHover,
    getOnBackgroundClick: () => onBackgroundClick,
    getOnOpenSquareClick: () => onOpenSquareClick,
    onZoomEvent: (event) => {
      if (interactive) {
        reportCanvasZoom(event.transform.k < ZOOM_MAX - 1e-6, event.transform.k > ZOOM_MIN + 1e-6);
      }
    },
  });

  const { tooltipCtrl, cornerMarksCtrl, labelsCtrl, buildLayout, relayout, handleResize } = runtime;
  const { engageDim, releaseDim, resetDim } = runtime.hoverDim;
  const { syncMotifMark, syncRoleMark, updateCornerMarks } = cornerMarksCtrl;

  function computeInView() {
    const { vw, vh } = getFrameSize();
    return computeInViewIds({
      placedTiles,
      transform: currentTransform,
      offsetX: canvasOffsetX,
      offsetY: canvasOffsetY,
      vw,
      vh,
      insetRight,
    });
  }

  async function loadData() {
    const seq = ++loadSeq;
    const scope = quiltScope;
    loading = true;
    error = '';
    groupsMeta = null;
    firstBuild = true;
    try {
      const resp = await api(`nodes/tree${scope === 'my' ? '?scope=my' : ''}`);
      if (seq !== loadSeq) return;
      if (resp.tree) {
        treeData = resp.tree;
        affinityData = resp.affinity || [];
      } else {
        treeData = resp;
        affinityData = [];
      }

      if (scope === 'my') {
        const follows = getRemoteFollows();
        if (follows.length > 0) {
          const remoteGroups = await buildRemoteGroups(follows, {
            fetchInfo: fetchQuiltInfo,
            colorFor: colorForQuilt,
            onLiveNode: refreshFollowSnapshot,
          });
          if (seq !== loadSeq) return;
          if (remoteGroups.length > 0) {
            const homeOrigin = window.location.origin;
            const homeInfo = await fetchQuiltInfo(homeOrigin);
            if (seq !== loadSeq) return;
            groupsMeta = [
              {
                key: 'home',
                name: homeInfo?.name || 'This quilt',
                color: colorForQuilt(homeOrigin, homeInfo),
                reachable: true,
                home: true,
                children: treeData?.children || [],
              },
              ...remoteGroups,
            ];
            treeData = { children: groupsMeta.flatMap((g) => g.children) };
          }
        }
      }
    } catch (e) {
      if (seq === loadSeq) error = e.message;
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  function stepZoom(direction) {
    if (!svgSelection || !zoomBehavior) return;
    const { vw, vh } = getContainerSize();
    const { fitPadLeft } = fitInsets(vw);
    const fitPadRight = Math.round(vw * insetRight);
    const middle = [(vw + fitPadLeft - fitPadRight) / 2, (vh + insetTop) / 2];
    const dur = window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 200;
    svgSelection.interrupt('zoomFit');
    svgSelection.transition('zoomStep').duration(dur).ease(d3.easeCubicOut)
      .call(zoomBehavior.scaleBy, direction > 0 ? ZOOM_STEP : 1 / ZOOM_STEP, middle);
  }

  $effect(() => {
    const td = treeData;
    const el = containerEl;
    untrack(() => {
      if (el && td?.children?.length > 0 && !layoutBuilt) buildLayout();
    });
  });

  $effect(() => {
    const ids = visibleIds;
    untrack(() => {
      if (tileMap.size > 0) relayout(ids);
    });
  });

  $effect(() => {
    const id = focusPatchId;
    untrack(() => {
      if (!interactive) return;
      if (!id) {
        releaseDim();
        return;
      }
      const inView = computeInView();
      if (inView && !inView.includes(id)) {
        releaseDim();
        return;
      }
      engageDim(id);
    });
  });

  let prevColorMode = getColorMode();
  $effect(() => {
    const mode = getColorMode();
    untrack(() => {
      if (mode === prevColorMode) return;
      prevColorMode = mode;
      if (!layoutBuilt) return;
      resetDim();
      layoutBuilt = false;
      tileMap = new Map();
      buildLayout();
    });
  });

  let lastInView = '';
  $effect(() => {
    const t = currentTransform;
    const tiles = placedTiles;
    const inset = insetRight;
    untrack(() => {
      if (!onInViewChange) return;
      void t; void tiles; void inset;
      const ids = computeInView();
      if (!ids) return;
      const key = ids.join(',');
      if (key === lastInView) return;
      lastInView = key;
      onInViewChange(ids);
    });
  });

  $effect(() => {
    const slug = selectedPatchSlug;
    untrack(() => {
      void slug;
      if (placedTiles.length > 0) labelsCtrl.updateLabels();
    });
  });

  $effect(() => {
    const roles = myPatchRoles;
    const scope = quiltScope;
    untrack(() => {
      void roles; void scope;
      if (cornerMarksCtrl.size === 0) return;
      for (const entry of cornerMarksCtrl.values()) syncRoleMark(entry);
      updateCornerMarks();
    });
  });

  $effect(() => {
    getTagVocabulary();
    untrack(() => {
      if (cornerMarksCtrl.size === 0) return;
      for (const entry of cornerMarksCtrl.values()) syncMotifMark(entry);
      updateCornerMarks();
      if (placedTiles.length > 0) labelsCtrl.updateLabels();
    });
  });

  $effect(() => {
    if (!interactive) return;
    return attachCanvasZoom(stepZoom);
  });

  $effect(() => {
    const el = containerEl;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => {
      frameSize = null;
      clearTimeout(resizeTimer);
      resizeTimer = setTimeout(handleResize, 150);
    });
    ro.observe(el);
    return () => {
      ro.disconnect();
      clearTimeout(resizeTimer);
      runtime.cancelBuildRetry();
    };
  });

  let lastInsetRight = null;
  $effect(() => {
    const inset = insetRight;
    untrack(() => {
      const prev = lastInsetRight;
      lastInsetRight = inset;
      if (prev === null || prev === inset) return;
      if (!svgSelection || !zoomBehavior || !placedTiles.length) return;
      const { vw } = getContainerSize();
      const dx = computePaneShiftDx(vw, prev, inset);
      if (!dx) return;
      const t = currentTransform;
      svgSelection.transition('paneWidth').duration(150).ease(d3.easeCubicInOut)
        .call(zoomBehavior.transform,
          d3.zoomIdentity.translate(t.x + dx, t.y).scale(t.k));
    });
  });

  onMount(() => {
    loadData();
    if (interactive && canHover()) tooltipCtrl.mount();
    document.fonts?.ready?.then(() => runtime.onFontsReady());
    return () => runtime.destroy();
  });

  $effect(() => {
    if (!interactive) return;
    const cleanups = [containerEl, labelsEl].map(blockPageZoom);
    return () => cleanups.forEach((fn) => fn());
  });

  let prevScope = quiltScope;
  let prevFollowCount = -1;
  $effect(() => {
    const scope = quiltScope;
    const followCount = scope === 'my' ? getRemoteFollows().length : -1;
    if (scope !== prevScope ||
        (prevFollowCount !== -1 && followCount !== -1 && followCount !== prevFollowCount)) {
      prevScope = scope;
      prevFollowCount = followCount;
      layoutBuilt = false;
      tileMap.clear();
      loadData();
    } else {
      prevFollowCount = followCount;
    }
  });
</script>

<svelte:window onresize={handleResize} />

{#if loading}
  <div class="canvas-state" style="padding-right: {insetRight * 100}%">
    <div class="lt-spinner loading-spinner"></div>
    <p>Loading quilt...</p>
  </div>
{:else if error}
  <div class="canvas-state" style="padding-right: {insetRight * 100}%">
    <p>{error}</p>
    <button class="lt-btn lt-btn-secondary" onclick={loadData}>Try Again</button>
  </div>
{:else if !treeData?.children?.length}
  <div class="canvas-state" style="padding-right: {insetRight * 100}%">
    {#if filterTags.length > 0 || searchQuery.trim()}
      <p>
        No patches match your
        {filterTags.length > 0 && searchQuery.trim() ? 'search and filter'
          : filterTags.length > 0 ? 'filter' : 'search'}{quiltScope === 'my' ? ' in My Quilt' : ''}.
      </p>
      {#if filterTags.length > 0 || canSuggest}
        <div class="empty-actions">
          {#if filterTags.length > 0}
            <button class="lt-btn lt-btn-secondary" onclick={onClearFilter}>Clear filter</button>
          {/if}
          {#if canSuggest}
            <button class="lt-btn lt-btn-secondary" onclick={suggestPatch}>Suggest a patch</button>
          {/if}
        </div>
      {/if}
    {:else if quiltScope === 'my'}
      <div class="open-square-alone" aria-hidden="true"><Plus size={28} weight="bold" /></div>
      <p>Your quilt is empty for now.</p>
      <p class="lt-muted">It fills in with the patches you follow and join.</p>
      <div class="empty-actions">
        <button class="lt-btn lt-btn-primary" onclick={() => navigate(OPEN_SQUARE_HREF)}>Find patches</button>
        <button class="lt-btn lt-btn-secondary" onclick={() => navigate(scopedPath('quilt', 'local'))}>Browse the whole quilt</button>
      </div>
      <HomePatchOffer />
    {:else}
      <p>This quilt is empty.</p>
      <p class="lt-muted">Create the first patch to get started.</p>
    {/if}
  </div>
{:else}
  <div class="canvas-container lt-fill-canvas lt-texture-grain" class:non-interactive={!interactive} bind:this={containerEl}></div>
  <div class="labels-layer" bind:this={labelsEl}></div>
  {#if visibleIds.size === 0 && (filterTags.length > 0 || searchQuery.trim())}
    <div class="canvas-state canvas-empty-overlay" style="padding-right: {insetRight * 100}%">
      <p>
        No patches match your
        {filterTags.length > 0 && searchQuery.trim() ? 'search and filter'
          : filterTags.length > 0 ? 'filter' : 'search'}{quiltScope === 'my' ? ' in My Quilt' : ''}.
      </p>
      {#if filterTags.length > 0 || canSuggest}
        <div class="empty-actions">
          {#if filterTags.length > 0}
            <button class="lt-btn lt-btn-secondary" onclick={onClearFilter}>Clear filter</button>
          {/if}
          {#if canSuggest}
            <button class="lt-btn lt-btn-secondary" onclick={suggestPatch}>Suggest a patch</button>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
{/if}

<style>
  .canvas-container {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    z-index: 0;
    background: var(--color-bg);
    overflow: hidden;
    touch-action: none;
  }

  .canvas-container :global(rect.overlay) {
    transition: fill 160ms ease;
  }

  .canvas-container :global(svg) {
    display: block;
    cursor: grab;
  }

  .canvas-container :global(svg:active) {
    cursor: grabbing;
  }

  .canvas-container :global(.open-square) {
    outline: none;
  }
  .canvas-container :global(.open-square-cloth) {
    fill: var(--color-surface);
    fill-opacity: 0.6;
    stroke: var(--color-text-muted);
    stroke-width: 1.5;
    stroke-dasharray: 6 5;
    vector-effect: non-scaling-stroke;
    transition: stroke 150ms ease, fill-opacity 150ms ease;
  }
  .canvas-container :global(.open-square:hover .open-square-cloth),
  .canvas-container :global(.open-square:focus-visible .open-square-cloth) {
    stroke: var(--color-primary);
    fill-opacity: 0.85;
  }
  .canvas-container :global(.open-square:focus-visible .open-square-cloth) {
    stroke-width: 2.5;
  }
  .canvas-container :global(.open-square-mark line) {
    stroke: var(--color-text-muted);
    stroke-linecap: round;
    transition: stroke 150ms ease;
  }
  .canvas-container :global(.open-square:hover .open-square-mark line),
  .canvas-container :global(.open-square:focus-visible .open-square-mark line) {
    stroke: var(--color-primary);
  }
  .canvas-container :global(.open-square-label) {
    fill: var(--color-text);
    font-family: 'Space Grotesk Variable', system-ui, sans-serif;
    font-weight: 600;
    pointer-events: none;
  }

  .open-square-alone {
    width: 88px;
    height: 88px;
    display: grid;
    place-items: center;
    margin: 0 auto var(--space-3, 12px);
    border: 2px dashed var(--color-text-muted);
    border-radius: 6px;
    background: color-mix(in srgb, var(--color-surface) 60%, transparent);
    color: var(--color-text-muted);
  }

  .canvas-container.non-interactive {
    touch-action: auto;
  }

  .canvas-container.non-interactive :global(svg),
  .canvas-container.non-interactive :global(svg:active) {
    cursor: default;
  }

  .labels-layer {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    z-index: 1;
    pointer-events: none;
    overflow: hidden;
  }

  :global(.patch-label) {
    position: absolute;
    left: 0;
    top: 0;
    width: max-content;
    transform: translate(-50%, -50%);
    color: var(--color-label-text);
    padding: 0.2em 0.4em;
    border-radius: 0.5em;
    font-size: var(--pw-label-font);
    font-weight: 600;
    pointer-events: auto;
    cursor: pointer;
    touch-action: none;
    display: flex;
    flex-direction: row;
    align-items: center;
    justify-content: center;
    text-align: center;
    line-height: 1.3;
    border: 1px solid var(--lt-thread);
    font-family: 'Space Grotesk Variable', system-ui, sans-serif;
    color: var(--color-text);
  }

  :global(.patch-label:active) {
    cursor: grabbing;
  }

  :global(.patch-label.gesture-holdover) {
    visibility: hidden;
    pointer-events: none;
  }

  :global(.patch-label.selected) {
    font-weight: 700;
    border-color: var(--color-primary);
  }

  /* Unclaimed outline (CONTEXT.md): dashes where a held patch's badge has a
     hairline. The border keeps its width, so badgeType()'s measurement holds. */
  :global(.patch-label.unclaimed) {
    border-style: dashed;
    border-color: var(--color-text-muted);
  }

  :global(.patch-label.unclaimed.selected) {
    border-color: var(--color-primary);
  }

  :global(.patch-label .label-motif) {
    flex-shrink: 0;
    width: 1.15em;
    height: 1.15em;
    margin-right: 0.3em;
    color: var(--color-text-muted);
  }

  :global(.patch-label.selected .label-motif) {
    color: inherit;
  }

  :global(.patch-label .label-name) {
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    text-overflow: ellipsis;
    text-wrap: balance;
    word-break: break-word;
    min-width: 0;
  }

  .canvas-state {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    z-index: 0;
    background: var(--lt-canvas, var(--color-bg));
    color: var(--color-text-muted);
    gap: 0.75rem;
  }

  .canvas-empty-overlay {
    background: none;
    z-index: 5;
    pointer-events: none;
  }

  .canvas-empty-overlay .lt-btn {
    pointer-events: auto;
  }

  .empty-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.5rem;
  }

  .loading-spinner {
    font-size: 32px;
    border-width: 3px;
  }

  :global(.canvas-tooltip) {
    display: none;
    position: fixed;
    z-index: 200;
    background: var(--color-surface);
    border: 2px solid var(--lt-thread, #ccc);
    border-radius: 6px;
    padding: 0.6rem 0.8rem;
    max-width: 280px;
    font-size: 0.85rem;
    filter: drop-shadow(var(--lt-shadow-x, 3px) var(--lt-shadow-y, 3px) 0 var(--lt-shadow-color, rgba(0,0,0,0.15)));
    pointer-events: none;
    font-family: 'Space Grotesk Variable', system-ui, sans-serif;
  }

  :global(.canvas-tooltip .tip-desc) {
    color: var(--color-text-muted);
    margin-top: 0.25rem;
    font-size: 0.8rem;
    line-height: 1.4;
  }

  :global(.canvas-tooltip .tip-meta) {
    margin-top: 0.35rem;
    font-size: 0.75rem;
    color: var(--color-text-muted);
  }

  :global(.canvas-tooltip .tip-tags) {
    display: block;
    font-style: italic;
    margin-bottom: 0.15rem;
  }

  :global(.canvas-tooltip .tip-role) {
    font-size: 0.72rem;
    color: var(--color-text-muted);
    margin-top: 2px;
  }

  :global(.canvas-tooltip .tip-role-mark) {
    font-size: 0.8rem;
  }

  :global(.canvas-tooltip .tip-unclaimed) {
    display: inline-block;
    font-size: 0.65rem;
    color: var(--color-text-muted);
    border: 1px solid var(--color-border);
    border-radius: 3px;
    padding: 0 4px;
    margin-top: 2px;
  }
</style>
