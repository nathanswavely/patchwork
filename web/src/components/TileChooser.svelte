<script>
  /**
   * The Appearance step of patch creation: a preset (a curated block in a
   * palette) or a block of the patch's own, drafted in the same drafter
   * Patch Settings uses (docs/adr/029). A preset is already picked, so the
   * step asks nothing of someone who does not care.
   *
   * tile: { mode, palette, block, draftBlock, bundle, rotation, icon }, the
   * page's state, bound. Switching to a preset keeps the drafted block in
   * it; only the selected mode is saved (lib/tileChoice.js appearanceFor).
   */
  import { PALETTES, PALETTE_KEYS } from '../lib/quiltTheme.js';
  import { BLOCKS } from '../lib/quiltBlocks.js';
  import { MOTIFS, MOTIF_KEYS } from '../lib/patchIcons.js';
  import { paletteBundle, presetPalette, tileBlock, tilePalette } from '../lib/tileChoice.js';
  import BlockDrafter from './BlockDrafter.svelte';
  import SegmentedControl from './SegmentedControl.svelte';
  import TilePreview from './TilePreview.svelte';

  let { tile = $bindable(), disabled = false } = $props();

  const PREVIEW_SIZE = 84;
  const THUMB_SIZE = 40;

  let previewBlock = $derived(tileBlock(tile));
  let previewPalette = $derived(tilePalette(tile));
  let chipPalette = $derived(presetPalette(tile.palette));

  function chooseMode(mode) {
    // A drafted block starts in the fabrics of the preset on screen, so the
    // first piece is already this tile's colors.
    if (mode === 'draft' && !tile.bundle.length) tile.bundle = paletteBundle(tile.palette);
    tile.mode = mode;
  }
</script>

<div class="tile-chooser">
  <SegmentedControl
    label="Tile"
    options={[
      { value: 'preset', label: 'Use a preset' },
      { value: 'draft', label: 'Design your own' },
    ]}
    value={tile.mode}
    onchange={chooseMode}
  />

  <div class="tile-current">
    <div class="tile-frame">
      <TilePreview block={previewBlock} palette={previewPalette} rotation={tile.rotation} size={PREVIEW_SIZE} />
    </div>
    <button
      type="button"
      class="lt-btn lt-btn-secondary lt-btn-sm"
      onclick={() => { tile.rotation = (tile.rotation + 90) % 360; }}
      {disabled}
      title="Rotate 90°"
    >
      Rotate
    </button>
  </div>

  {#if tile.mode === 'preset'}
    <div class="field">
      <span class="lt-label">Palette</span>
      <div class="palette-row" role="group" aria-label="Palette">
        {#each PALETTE_KEYS as key (key)}
          {@const p = PALETTES[key]}
          <button
            type="button"
            class="palette-chip"
            class:selected={tile.palette === key}
            onclick={() => { tile.palette = key; }}
            {disabled}
            title="{p.name}: {p.subtitle}"
            aria-label={p.name}
            aria-pressed={tile.palette === key}
          >
            <span style="background: {p.primary}"></span>
            <span style="background: {p.secondary}"></span>
            <span style="background: {p.bg}"></span>
          </button>
        {/each}
      </div>
    </div>
    <div class="field">
      <span class="lt-label">Block</span>
      <div class="block-row" role="group" aria-label="Block">
        {#each BLOCKS as block (block.key)}
          <button
            type="button"
            class="block-chip"
            class:selected={tile.block === block.key}
            onclick={() => { tile.block = block.key; }}
            {disabled}
            title={block.name}
            aria-label={block.name}
            aria-pressed={tile.block === block.key}
          >
            <TilePreview block={block.key} palette={chipPalette} size={THUMB_SIZE} label={block.name} />
          </button>
        {/each}
      </div>
    </div>
  {:else}
    <BlockDrafter bind:draft={tile.draftBlock} bind:bundle={tile.bundle} />
  {/if}

  <div class="field">
    <span class="lt-label">Motif</span>
    <p class="lt-hint field-hint">
      Optional. The mark that appears beside the name on the quilt.
      Unset, it follows your first tag.
    </p>
    <div class="motif-grid">
      {#each MOTIF_KEYS as key (key)}
        {@const m = MOTIFS[key]}
        {@const MotifIcon = m.component}
        <button
          type="button"
          class="motif-swatch"
          class:selected={tile.icon === key}
          onclick={() => { tile.icon = tile.icon === key ? '' : key; }}
          {disabled}
          title={m.name}
          aria-pressed={tile.icon === key}
          aria-label={m.name}
        >
          <MotifIcon size={18} weight="fill" />
        </button>
      {/each}
    </div>
  </div>
</div>

<style>
  .tile-chooser {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .tile-current {
    display: flex;
    align-items: flex-end;
    gap: 0.75rem;
  }

  .tile-frame {
    border-radius: 4px;
    border: 2px solid var(--lt-thread, var(--color-border));
    overflow: hidden;
    flex-shrink: 0;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .field-hint {
    margin-bottom: 0.5rem;
  }

  .palette-row,
  .block-row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }

  .palette-chip {
    display: flex;
    width: 44px;
    height: 26px;
    border: 2px solid var(--color-border);
    border-radius: 4px;
    overflow: hidden;
    padding: 0;
    cursor: pointer;
    transition: border-color 120ms ease;
  }

  .palette-chip span {
    flex: 1;
  }

  .block-chip {
    display: flex;
    padding: 2px;
    border: 2px solid var(--color-border);
    border-radius: 4px;
    background: var(--color-surface);
    cursor: pointer;
    transition: border-color 120ms ease;
  }

  .block-chip > :global(svg) {
    border-radius: 2px;
  }

  .palette-chip:hover,
  .block-chip:hover {
    border-color: var(--color-text-muted);
  }

  .palette-chip.selected,
  .block-chip.selected {
    border-color: var(--color-primary);
  }

  .motif-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(40px, 1fr));
    gap: 0.35rem;
  }

  .motif-swatch {
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0.45rem;
    border: 2px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    color: var(--color-text);
    cursor: pointer;
    transition: border-color 120ms ease;
  }

  .motif-swatch:hover {
    border-color: var(--color-text-muted);
  }

  .motif-swatch.selected {
    border-color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 10%, var(--color-surface));
  }
</style>
