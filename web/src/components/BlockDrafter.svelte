<script>
  import {
    addSeam,
    anchorsFor,
    facesForCell,
    facesForDraft,
    polygonCentroid,
    pointInPolygon,
    SEAM_BUDGET,
    MAX_GRID,
    maxLogoSpan,
    placeLogoSquare,
  } from '../lib/draftGeometry.js';
  import BundlePicker from './BundlePicker.svelte';
  import SegmentedControl from './SegmentedControl.svelte';

  // draft: {grid, seams, colors} in quarter-cell units (docs/adr/029).
  // bundle: 1-6 hex fabrics off the wall; slot 0 is the identity color.
  // previewLabel: where the small preview is showing the block — a tile on
  // the quilt, or the quilt's own icon in the switcher (docs/adr/043).
  let {
    draft = $bindable(),
    bundle = $bindable(),
    previewLabel = 'at quilt size',
    // logoTool: offer the Logo tool, which places the one square of the
    // block that shows the patch's logo
    // (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md). logo: that logo
    // ({url}), or null while the patch has none and the square is empty.
    logoTool = false,
    logo = null,
  } = $props();

  const CANVAS = 336;

  let tool = $state('sew'); // 'sew' | 'color' | 'unpick' | 'logo'
  let selectedSlot = $state(0);
  let pendingAnchor = $state(null); // first anchor of a seam being sewn

  let unit = $derived(CANVAS / (4 * draft.grid));
  let anchors = $derived(anchorsFor(draft.grid));
  let cells = $derived(facesForDraft(draft));
  let seamsLeft = $derived(SEAM_BUDGET - draft.seams.length);

  function slotColor(i) {
    return bundle[i] ?? bundle[i % bundle.length] ?? '#cccccc';
  }

  function pieceFill(r, c, i) {
    return slotColor(draft.colors[`${r},${c}`]?.[i] ?? 0);
  }

  /**
   * Rebuild the colors map for a new seam set: each new piece inherits
   * the fabric of the old piece containing its centroid, so sewing and
   * unpicking never scramble what's already colored.
   */
  function reassignColors(newSeams) {
    const colors = {};
    for (let r = 0; r < draft.grid; r++) {
      for (let c = 0; c < draft.grid; c++) {
        const key = `${r},${c}`;
        const oldFaces = facesForCell(draft.seams, r, c);
        const oldSlots = draft.colors[key] || [];
        const newFaces = facesForCell(newSeams, r, c);
        const slots = newFaces.map((f) => {
          const [cx, cy] = polygonCentroid(f);
          const idx = oldFaces.findIndex((of) => pointInPolygon(of, cx, cy));
          return idx >= 0 ? (oldSlots[idx] ?? 0) : 0;
        });
        if (slots.some((s) => s !== 0)) colors[key] = slots;
      }
    }
    return colors;
  }

  function clickAnchor(a) {
    if (tool !== 'sew') return;
    if (!pendingAnchor) {
      pendingAnchor = a;
      return;
    }
    if (pendingAnchor[0] === a[0] && pendingAnchor[1] === a[1]) {
      pendingAnchor = null; // clicked the same anchor: cancel
      return;
    }
    const seam = [pendingAnchor[0], pendingAnchor[1], a[0], a[1]];
    // Merge with any collinear seam this one touches or overlaps (a
    // continued line is one seam, not two) before charging the budget —
    // a continuation shouldn't be blocked just because the count was
    // already at 24.
    const newSeams = addSeam(draft.seams, seam);
    if (newSeams.length > SEAM_BUDGET) {
      pendingAnchor = null;
      return;
    }
    draft.colors = reassignColors(newSeams);
    draft.seams = newSeams;
    pendingAnchor = null;
  }

  // Sewing takes the anchor nearest the pointer rather than asking for a
  // hit on a 7px dot. At 10×10 the anchors sit 18px apart on a phone, and a
  // fingertip is wider than that; the canvas takes the tap and finds the
  // anchor it meant. The reach is in screen pixels, so it is the same for a
  // finger at any grid, and a tap nowhere near an anchor still does nothing.
  const SNAP_PX = 24;
  let hoverAnchor = $state(null);

  function nearestAnchor(e) {
    const svg = e.currentTarget;
    const rect = svg.getBoundingClientRect();
    // Measured from the content box: the canvas wears a border, and the
    // anchors are laid out inside it.
    const width = svg.clientWidth || rect.width;
    if (!width) return null;
    const scale = CANVAS / width;
    const x = (e.clientX - rect.left - svg.clientLeft) * scale;
    const y = (e.clientY - rect.top - svg.clientTop) * scale;
    const reach = SNAP_PX * scale;
    let best = null;
    let bestDist = Infinity;
    for (const a of anchors) {
      const d = Math.hypot(a[0] * unit - x, a[1] * unit - y);
      if (d < bestDist) {
        best = a;
        bestDist = d;
      }
    }
    return bestDist <= reach ? best : null;
  }

  let logoSpans = $derived(Array.from({ length: maxLogoSpan(draft.grid) }, (_, i) => i + 1));
  let logoBox = $derived(draft.logo
    ? { x: draft.logo.col * 4 * unit, y: draft.logo.row * 4 * unit, side: draft.logo.span * 4 * unit }
    : null);

  // The Logo tool puts the square's top-left cell under the tap, moved in
  // where the square would otherwise hang off the block.
  function placeLogo(e) {
    const svg = e.currentTarget;
    const rect = svg.getBoundingClientRect();
    const width = svg.clientWidth || rect.width;
    if (!width) return;
    const cell = width / draft.grid;
    const col = Math.floor((e.clientX - rect.left - svg.clientLeft) / cell);
    const row = Math.floor((e.clientY - rect.top - svg.clientTop) / cell);
    const sq = placeLogoSquare(draft.grid, col, row, draft.logo?.span ?? 1);
    if (sq) draft.logo = sq;
  }

  function resizeLogo(e) {
    if (!draft.logo) return;
    draft.logo = placeLogoSquare(draft.grid, draft.logo.col, draft.logo.row, +e.target.value);
  }

  function canvasClick(e) {
    if (tool === 'logo') {
      placeLogo(e);
      return;
    }
    if (tool !== 'sew') return;
    const a = nearestAnchor(e);
    if (a) clickAnchor(a);
  }

  function canvasMove(e) {
    if (tool !== 'sew' || e.pointerType !== 'mouse') {
      hoverAnchor = null;
      return;
    }
    hoverAnchor = nearestAnchor(e);
  }

  function isAnchor(a, b) {
    return !!b && a[0] === b[0] && a[1] === b[1];
  }

  function clickPiece(r, c, i) {
    if (tool !== 'color') return;
    const key = `${r},${c}`;
    const faceCount = facesForCell(draft.seams, r, c).length;
    const slots = [...(draft.colors[key] || [])];
    while (slots.length < faceCount) slots.push(0);
    slots[i] = selectedSlot;
    if (slots.some((s) => s !== 0)) {
      draft.colors[key] = slots;
    } else {
      delete draft.colors[key];
    }
  }

  function unpickSeam(idx) {
    if (tool !== 'unpick') return;
    const newSeams = draft.seams.filter((_, i) => i !== idx);
    draft.colors = reassignColors(newSeams);
    draft.seams = newSeams;
  }

  function changeGrid(e) {
    const g = +e.target.value;
    if (g === draft.grid) return;
    if (draft.seams.length && !confirm('Changing the grid clears your seams (colors of surviving cells stay). Continue?')) {
      e.target.value = draft.grid;
      return;
    }
    // Anchors are a function of grid size: seams can't survive, cell
    // colors can (collapsed to the cell's first piece's fabric).
    const colors = {};
    for (const [key, slots] of Object.entries(draft.colors)) {
      const [r, c] = key.split(',').map(Number);
      if (r < g && c < g && slots[0]) colors[key] = [slots[0]];
    }
    pendingAnchor = null;
    const kept = draft.logo && placeLogoSquare(g, draft.logo.col, draft.logo.row, draft.logo.span);
    draft = kept ? { grid: g, seams: [], colors, logo: kept } : { grid: g, seams: [], colors };
  }

</script>

{#snippet pieces(interactive)}
  {#each cells as cell (`${cell.r},${cell.c}`)}
    {#each cell.faces as poly, i}
      {#if interactive}
        <polygon
          points={poly.map(([x, y]) => `${x * unit},${y * unit}`).join(' ')}
          fill={pieceFill(cell.r, cell.c, i)}
          class="piece"
          class:colorable={tool === 'color'}
          role="button"
          tabindex="-1"
          onclick={() => clickPiece(cell.r, cell.c, i)}
          onkeydown={() => {}}
        />
      {:else}
        <!-- The preview shows the block as the quilt will draw it, so it
             seals its seams the way the quilt renderer does: without the
             matching outline, abutting pieces each cover half the pixel
             their shared edge lands in and the page shows through as a
             grid (web/src/lib/quiltBlocks.js). The drafting canvas above
             keeps its separate pieces — they're the click targets, and it
             draws the grid on purpose. -->
        <polygon
          points={poly.map(([x, y]) => `${x * unit},${y * unit}`).join(' ')}
          fill={pieceFill(cell.r, cell.c, i)}
          stroke={pieceFill(cell.r, cell.c, i)}
          stroke-width="1"
          stroke-linejoin="round"
          vector-effect="non-scaling-stroke"
        />
      {/if}
    {/each}
  {/each}
{/snippet}

{#snippet logoSquare(outlined)}
  {#if logoBox}
    {#if logo?.url}
      <image href={logo.url} x={logoBox.x} y={logoBox.y} width={logoBox.side} height={logoBox.side} class="logo-image" />
    {/if}
    {#if outlined}
      <rect x={logoBox.x} y={logoBox.y} width={logoBox.side} height={logoBox.side} class="logo-square" class:empty={!logo?.url} />
      {#if !logo?.url}
        <text x={logoBox.x + logoBox.side / 2} y={logoBox.y + logoBox.side / 2} class="logo-square-label">Logo</text>
      {/if}
    {/if}
  {/if}
{/snippet}

<div class="drafter">
  <div class="drafter-toolbar">
    <label class="grid-select">
      Grid
      <select value={draft.grid} onchange={changeGrid}>
        {#each Array.from({ length: MAX_GRID }, (_, i) => i + 1) as g}
          <option value={g}>{g}×{g}</option>
        {/each}
      </select>
    </label>
    <SegmentedControl
      label="Drafting tool"
      options={[
        { value: 'sew', label: 'Sew', title: 'Sew a seam between two anchors' },
        { value: 'color', label: 'Color', title: 'Color pieces with the selected fabric' },
        { value: 'unpick', label: 'Unpick', title: 'Remove a seam' },
        ...(logoTool ? [{ value: 'logo', label: 'Logo', title: 'Place the logo square' }] : []),
      ]}
      value={tool}
      onchange={(v) => { tool = v; if (v !== 'sew') pendingAnchor = null; }}
    />
    <span class="seam-budget" class:spent={seamsLeft === 0}>
      {draft.seams.length} of {SEAM_BUDGET} seams
    </span>
  </div>

  <p class="lt-muted drafter-hint">
    {#if tool === 'sew'}
      Click two anchors to sew a seam. Seams split every piece they cross.
    {:else if tool === 'color'}
      Tap a piece to color it with fabric {selectedSlot + 1}.
    {:else if tool === 'unpick'}
      Tap a seam to unpick it. Pieces keep their fabric where they survive.
    {:else if !logoSpans.length}
      A logo needs a grid of 2×2 or larger.
    {:else}
      Tap a cell to put the logo there.
    {/if}
  </p>

  {#if tool === 'logo' && draft.logo}
    <div class="logo-tool">
      <label class="grid-select">
        Size
        <select value={draft.logo.span} onchange={resizeLogo}>
          {#each logoSpans as n}
            <option value={n}>{n}×{n}</option>
          {/each}
        </select>
      </label>
      <button type="button" class="lt-btn lt-btn-ghost lt-btn-sm" onclick={() => { delete draft.logo; }}>
        Remove square
      </button>
    </div>
  {/if}

  <div class="drafter-body">
    <!-- The canvas takes a pointer and snaps it to an anchor. Drafting has
         never had a keyboard path (the anchors it replaces were tabindex -1
         with an empty key handler); that is its own piece of work. -->
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
    <svg
      class="drafter-canvas"
      viewBox="0 0 {CANVAS} {CANVAS}"
      width={CANVAS}
      height={CANVAS}
      role="img"
      aria-label="Block drafting canvas"
      class:sewing={tool === 'sew'}
      class:placing={tool === 'logo'}
      onclick={canvasClick}
      onpointermove={canvasMove}
      onpointerleave={() => { hoverAnchor = null; }}
    >
      {@render pieces(true)}
      {@render logoSquare(true)}

      <!-- Cell walls, for orientation -->
      {#each Array.from({ length: draft.grid + 1 }, (_, i) => i) as i}
        <line x1={i * 4 * unit} y1="0" x2={i * 4 * unit} y2={CANVAS} class="gridline" />
        <line x1="0" y1={i * 4 * unit} x2={CANVAS} y2={i * 4 * unit} class="gridline" />
      {/each}

      <!-- Seams, drawn as stitching -->
      {#each draft.seams as s, i}
        <line
          x1={s[0] * unit} y1={s[1] * unit} x2={s[2] * unit} y2={s[3] * unit}
          class="seam-hit"
          class:unpickable={tool === 'unpick'}
          role="button"
          tabindex="-1"
          onclick={() => unpickSeam(i)}
          onkeydown={() => {}}
        />
        <line
          x1={s[0] * unit} y1={s[1] * unit} x2={s[2] * unit} y2={s[3] * unit}
          class="seam-line"
        />
      {/each}

      <!-- Anchors (sew mode) -->
      {#if tool === 'sew'}
        {#each anchors as a (a[0] + ':' + a[1])}
          <!-- Drawn only: the canvas takes the tap and snaps it to the
               nearest anchor (canvasClick). -->
          <circle
            cx={a[0] * unit}
            cy={a[1] * unit}
            r={isAnchor(a, pendingAnchor) ? 6 : 3.5}
            class="anchor"
            class:pending={isAnchor(a, pendingAnchor)}
            class:hover={isAnchor(a, hoverAnchor)}
          />
        {/each}
      {/if}
    </svg>

    <div class="drafter-side">
      <div class="mini-preview">
        <svg viewBox="0 0 {CANVAS} {CANVAS}" width="40" height="40" role="img" aria-label="Block {previewLabel}">
          {@render pieces(false)}
          {@render logoSquare(false)}
        </svg>
        <span class="lt-muted">{previewLabel}</span>
      </div>

      <BundlePicker
        bind:bundle
        bind:selectedSlot
        hint="Fabric {selectedSlot + 1} colors the pieces you pick. Pick its fabric from the wall:"
      />
    </div>
  </div>

</div>

<style>
  .logo-tool {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.75rem;
    margin-bottom: 0.6rem;
  }

  .logo-image,
  .logo-square,
  .logo-square-label {
    pointer-events: none;
  }

  .logo-square {
    fill: none;
    stroke: var(--color-text);
    stroke-width: 1.5;
    stroke-dasharray: 5 4;
  }

  .logo-square.empty {
    fill: color-mix(in srgb, var(--color-bg) 70%, transparent);
  }

  .logo-square-label {
    font-size: 12px;
    font-weight: 600;
    fill: var(--color-text);
    text-anchor: middle;
    dominant-baseline: central;
  }

  .drafter-canvas.placing {
    cursor: crosshair;
  }

  .drafter-toolbar {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
    margin-bottom: 0.6rem;
  }

  .grid-select {
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-text-muted);
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }

  /* Tighter through Liquid Textile's padding tokens, not padding: the
     select's chevron sits in the right padding they size. min-width fits
     "10×10", since Chromium's styled select is as wide as the choice
     showing and the toolbar beside it moved between grid sizes. */
  .grid-select select {
    --lt-field-pad-y: 0.2rem;
    --lt-field-pad-x: 0.35rem;
    min-width: 5.25em;
    font-size: inherit;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background-color: var(--color-surface);
    color: var(--color-text);
  }

  .seam-budget {
    font-size: 0.78rem;
    color: var(--color-text-muted);
    margin-left: auto;
  }

  .seam-budget.spent {
    color: var(--color-error);
    font-weight: 600;
  }

  .drafter-body {
    display: flex;
    gap: 1rem;
    align-items: flex-start;
  }

  .drafter-canvas {
    border: 2px solid var(--lt-thread, var(--color-border));
    border-radius: 4px;
    flex-shrink: 0;
    background: var(--color-surface);
  }

  .piece.colorable {
    cursor: pointer;
  }

  /* Mouse-driven SVG controls: suppress the default focus ring (these are
     tabindex="-1" and have their own hover/selected affordances). */
  .piece:focus,
  .anchor:focus,
  .seam-hit:focus {
    outline: none;
  }

  .gridline {
    stroke: var(--color-fabric-rule);
    stroke-width: 1;
    pointer-events: none;
  }

  .seam-line {
    stroke: var(--color-fabric-mark);
    stroke-width: 1.5;
    stroke-dasharray: 5 3;
    pointer-events: none;
  }

  .seam-hit {
    stroke: transparent;
    stroke-width: 10;
  }

  .seam-hit.unpickable {
    cursor: pointer;
  }

  .seam-hit.unpickable:hover + .seam-line {
    stroke: var(--color-error);
    stroke-width: 2.5;
  }

  .drafter-canvas.sewing {
    cursor: pointer;
  }

  .anchor {
    fill: var(--color-surface);
    stroke: var(--color-fabric-mark);
    stroke-width: 1.25;
    pointer-events: none;
  }

  .anchor.hover {
    fill: var(--color-primary);
  }

  .anchor.pending {
    fill: var(--color-primary);
    stroke: var(--color-on-fabric);
  }

  .drafter-side {
    min-width: 0;
    flex: 1;
  }

  .mini-preview {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
  }

  .mini-preview svg {
    border-radius: 2px;
    border: 1px solid var(--color-border);
  }

  .mini-preview .lt-muted {
    font-size: 0.72rem;
  }

  .drafter-hint {
    font-size: 0.78rem;
    margin: 0 0 0.5rem;
  }

  /* A finger: dots big enough to see where they are, a wider seam to
     unpick, and a toolbar at a finger's height. */
  @media (pointer: coarse) {
    .anchor {
      r: 4.5;
    }

    .anchor.pending {
      r: 7;
    }

    .seam-hit {
      stroke-width: 20;
    }

    .grid-select select {
      min-height: 40px;
      --lt-field-pad-y: 0;
      --lt-field-pad-x: 0.5rem;
    }
  }

  @media (max-width: 768px) {
    .drafter-body {
      flex-direction: column;
    }

    .drafter-canvas {
      width: 100%;
      height: auto;
    }
  }
</style>
