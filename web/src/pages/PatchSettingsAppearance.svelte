<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { ltTabs } from '../lib/lt.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { PALETTES, PALETTE_KEYS, paletteForPatch } from '../lib/quiltTheme.js';
  import { bundlePalette, presetPalette } from '../lib/tileChoice.js';
  import { BLOCKS, getBlockIndex, getRotation } from '../lib/quiltBlocks.js';
  import { MOTIFS, MOTIF_KEYS, motifKeyForPatch } from '../lib/patchIcons.js';
  import BundlePicker from '../components/BundlePicker.svelte';
  import BlockDrafter from '../components/BlockDrafter.svelte';
  import TilePreview from '../components/TilePreview.svelte';
  import LogoSettings from '../components/LogoSettings.svelte';
  import { isNarrow } from '../stores/viewport.svelte.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  // Draft starts from the patch's *effective* appearance: stored values
  // where chosen, hash-assigned/tag-derived values where not. Saving pins
  // everything. Two modes share the bundle, rotation, and motif:
  // 'traditional' picks a curated block, 'draft' opens the block drafter
  // (docs/adr/029).
  let draft = $state({
    mode: 'traditional',
    palette: '',
    block: '',
    draftBlock: { grid: 3, seams: [], colors: {} },
    bundle: [],
    rotation: 0,
    icon: '',
  });
  let seeded = $state('');
  let saving = $state(false);

  // The patch's logo, kept beside the draft so replacing it never re-seeds
  // what has not been saved (LogoSettings).
  let logo = $state(null);
  let logoFor = '';
  $effect(() => {
    if (node?.id && logoFor !== node.id) {
      logo = node.logo || null;
      logoFor = node.id;
    }
  });

  let stored = $derived(node?.appearance || null);
  let isPinned = $derived(stored != null);

  /** The appearance object a given draft state would save. */
  function buildAppearanceFrom(d) {
    const a = { rotation: d.rotation, icon: d.icon, bundle: [...d.bundle] };
    if (d.mode === 'draft') {
      a.block = JSON.parse(JSON.stringify(d.draftBlock));
    } else {
      a.block = d.block;
      if (d.palette) a.palette = d.palette;
    }
    return a;
  }

  // Re-seed the draft whenever the node (re)loads.
  $effect(() => {
    if (!node?.id) return;
    const ap = node.appearance || null;
    // raw: the block drafter always draws Default (docs/adr/112). A tool for
    // choosing fabric must show the fabric that was chosen — an admin who
    // picks Hi-Vis and is shown a muted swatch has been lied to by the picker.
    const pal = paletteForPatch(node.id, ap, { raw: true });
    const isDraft = !!ap?.block && typeof ap.block === 'object';
    const d = {
      mode: isDraft ? 'draft' : 'traditional',
      palette: pal.paletteKey || '',
      block: isDraft ? BLOCKS[0].key : BLOCKS[getBlockIndex(node.id, ap)].key,
      draftBlock: isDraft
        ? JSON.parse(JSON.stringify({ colors: {}, seams: [], ...ap.block }))
        : { grid: 3, seams: [], colors: {} },
      bundle: Array.isArray(ap?.bundle) && ap.bundle.length ? [...ap.bundle] : [...pal.slots],
      rotation: getRotation(node.id, ap),
      icon: motifKeyForPatch(node),
    };
    draft = d;
    seeded = JSON.stringify(buildAppearanceFrom(d));
  });

  let dirty = $derived(!!node?.id && JSON.stringify(buildAppearanceFrom(draft)) !== seeded);

  // The colors everything previews with. The bundle always wins — a
  // palette pick is just a pre-cut bundle (one color system).
  let draftPalette = $derived(draft.bundle.length ? bundlePalette(draft.bundle) : presetPalette(draft.palette));

  function pickPalette(key) {
    const p = PALETTES[key];
    draft.palette = key;
    draft.bundle = [p.primary, p.secondary, p.bg];
  }

  // A palette chip only stays "selected" while the bundle still is that
  // pre-cut; hand-editing fabrics makes the bundle custom.
  $effect(() => {
    if (!draft.palette) return;
    const p = PALETTES[draft.palette];
    if (!p) return;
    const cut = [p.primary, p.secondary, p.bg];
    const match =
      draft.bundle.length === 3 &&
      cut.every((c, i) => c.toLowerCase() === (draft.bundle[i] || '').toLowerCase());
    if (!match) draft.palette = '';
  });

  // --- Preview rendering (TilePreview runs the real quilt block renderers) ---
  const PREVIEW_SIZE = 168;
  const THUMB_SIZE = 56;
  let previewBlock = $derived(draft.mode === 'draft' ? draft.draftBlock : draft.block);

  // On a phone the preview and its Save sit two screens above the fabric
  // wall and blocks being picked from. Once there is something to save, a
  // small copy of the preview and the same Save ride along at the foot of
  // the screen, so each pick can be seen and kept where it was made.
  const MINI_SIZE = 44;
  let showSaveBar = $derived(isNarrow() && dirty);

  function rotate() {
    draft.rotation = (draft.rotation + 90) % 360;
  }

  async function save() {
    saving = true;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { appearance: buildAppearanceFrom(draft) } });
      showToast('Appearance saved', 'success');
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to save appearance', 'error');
    } finally {
      saving = false;
    }
  }

  async function reset() {
    saving = true;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { appearance: null } });
      showToast('Appearance reset', 'success');
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to reset appearance', 'error');
    } finally {
      saving = false;
    }
  }
</script>

<div class="appearance-settings">
  <p class="section-intro">
    Choose how this patch appears on the quilt. The first fabric of the
    bundle also becomes the patch's color on cards and labels.
  </p>

  <div class="preview-row">
    <div class="preview-frame">
      <div class="preview-tile">
        <TilePreview block={previewBlock} palette={draftPalette} rotation={draft.rotation} size={PREVIEW_SIZE} {logo} />
      </div>
      <button class="lt-btn lt-btn-secondary lt-btn-sm rotate-btn" onclick={rotate} title="Rotate 90°">
        Rotate ({draft.rotation}°)
      </button>
    </div>
    <div class="preview-meta">
      <p class="preview-status">
        {#if isPinned}
          This appearance is chosen by patch admins.
        {:else}
          This appearance was assigned automatically. Pick and save to make it yours.
        {/if}
      </p>
      <div class="preview-actions">
        <button class="lt-btn lt-btn-primary" onclick={save} disabled={saving || !dirty}>
          {saving ? 'Saving...' : 'Save appearance'}
        </button>
        {#if isPinned}
          <button class="lt-btn lt-btn-secondary" onclick={reset} disabled={saving}>
            Reset appearance
          </button>
        {/if}
      </div>
      {#if isPinned}
        <p class="lt-muted reset-hint">
          After a reset, the tile gets an automatically assigned look, which
          may change as the quilt grows.
        </p>
      {/if}
    </div>
  </div>

  <div class="lt-tabs mode-tabs" role="tablist" aria-label="Block source" use:ltTabs={{ onSelect: (t) => { draft.mode = t.dataset.value; } }}>
    <button role="tab" class="lt-tab" data-value="traditional" aria-selected={draft.mode === 'traditional'}>
      Traditional blocks
    </button>
    <button role="tab" class="lt-tab" data-value="draft" aria-selected={draft.mode === 'draft'}>
      Draft your own
    </button>
  </div>

  {#if draft.mode === 'traditional'}
    <div class="picker-group">
      <span class="picker-label">Palette</span>
      <p class="picker-hint lt-muted">
        Pre-cut bundles. Picking one fills your fabrics below.
      </p>
      <div class="palette-grid">
        {#each PALETTE_KEYS as key (key)}
          {@const p = PALETTES[key]}
          <button
            class="palette-swatch"
            class:selected={draft.palette === key}
            onclick={() => pickPalette(key)}
            title="{p.name}: {p.subtitle}"
            aria-pressed={draft.palette === key}
          >
            <span class="swatch-colors">
              <span style="background: {p.primary}"></span>
              <span style="background: {p.secondary}"></span>
              <span style="background: {p.bg}"></span>
            </span>
            <span class="swatch-name">{p.name}</span>
          </button>
        {/each}
      </div>
    </div>

    <div class="picker-group">
      <BundlePicker
        bind:bundle={draft.bundle}
        hint="Swap any fabric off the wall. The first is the patch's identity color."
      />
    </div>

    <div class="picker-group">
      <span class="picker-label">Block</span>
      <div class="block-grid">
        {#each BLOCKS as block (block.key)}
          <button
            class="block-thumb"
            class:selected={draft.block === block.key}
            onclick={() => { draft.block = block.key; }}
            title={block.name}
            aria-pressed={draft.block === block.key}
          >
            <span class="block-thumb-tile">
              <TilePreview block={block.key} palette={draftPalette} size={THUMB_SIZE} label={block.name} />
            </span>
            <span class="block-name">{block.name}</span>
          </button>
        {/each}
      </div>
    </div>
  {:else}
    <div class="picker-group">
      <BlockDrafter bind:draft={draft.draftBlock} bind:bundle={draft.bundle} logoTool={node?.status === 'active'} {logo} />
    </div>
  {/if}

  <!-- Nobody runs an unclaimed patch, so nobody there can say what its
       logo is (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md). -->
  {#if node?.status === 'active'}
    <LogoSettings {slug} {node} bind:logo />
  {/if}

  <div class="picker-group">
    <span class="picker-label">Motif</span>
    <p class="picker-hint lt-muted">
      The mark beside this patch's name on the quilt and on cards.
    </p>
    <div class="motif-grid">
      {#each MOTIF_KEYS as key (key)}
        {@const m = MOTIFS[key]}
        {@const MotifIcon = m.component}
        <button
          class="motif-swatch"
          class:selected={draft.icon === key}
          onclick={() => { draft.icon = key; }}
          title={m.name}
          aria-pressed={draft.icon === key}
          aria-label={m.name}
        >
          <span
            class="motif-badge"
            style="background: {draft.icon === key ? draftPalette.primary : 'transparent'}"
          >
            <MotifIcon size={18} weight="fill" color={draft.icon === key ? '#fff' : 'currentColor'} />
          </span>
        </button>
      {/each}
    </div>
  </div>

  {#if showSaveBar}
    <div class="save-bar">
      <div class="save-bar-tile">
        <TilePreview block={previewBlock} palette={draftPalette} rotation={draft.rotation} size={MINI_SIZE} {logo} />
      </div>
      <button class="lt-btn lt-btn-primary" onclick={save} disabled={saving || !dirty}>
        {saving ? 'Saving...' : 'Save appearance'}
      </button>
    </div>
  {/if}
</div>

<style>
  .appearance-settings {
    max-width: var(--pw-measure);
  }

  .section-intro {
    font-size: 0.88rem;
    color: var(--color-text-muted);
    margin-bottom: 1rem;
  }

  .preview-row {
    display: flex;
    gap: 1.25rem;
    align-items: flex-start;
    margin-bottom: 1.25rem;
  }

  .preview-frame {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    flex-shrink: 0;
  }

  .preview-tile {
    border-radius: 4px;
    border: 2px solid var(--lt-thread, var(--color-border));
    overflow: hidden;
    width: fit-content;
  }

  .preview-meta {
    min-width: 0;
  }

  .preview-status {
    font-size: 0.88rem;
    margin-bottom: 0.6rem;
  }

  .preview-actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .reset-hint {
    font-size: 0.78rem;
    margin-top: 0.5rem;
  }

  .mode-tabs {
    margin-bottom: 0.25rem;
  }

  .picker-group {
    padding: 0.75rem 0;
    border-top: 1px solid var(--color-border);
  }

  .picker-group:first-of-type {
    border-top: none;
  }

  .picker-label {
    display: block;
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--color-text-muted);
    margin-bottom: 0.6rem;
  }

  .palette-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(130px, 1fr));
    gap: 0.5rem;
  }

  .palette-swatch {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.4rem 0.5rem;
    border: 2px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    cursor: pointer;
    text-align: left;
    transition: border-color 120ms ease;
  }

  .palette-swatch:hover {
    border-color: var(--color-text-muted);
  }

  .palette-swatch.selected {
    border-color: var(--color-primary);
  }

  .swatch-colors {
    display: flex;
    flex-shrink: 0;
    width: 36px;
    height: 24px;
    border-radius: 3px;
    overflow: hidden;
  }

  .swatch-colors span {
    flex: 1;
  }

  .swatch-name {
    font-size: 0.78rem;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .picker-hint {
    font-size: 0.78rem;
    margin: -0.35rem 0 0.6rem;
  }

  .motif-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(44px, 1fr));
    gap: 0.4rem;
  }

  .motif-swatch {
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0.3rem;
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
  }

  .motif-badge {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    border-radius: 50%;
  }

  .block-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(82px, 1fr));
    gap: 0.5rem;
  }

  .block-thumb {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.3rem;
    padding: 0.5rem 0.25rem;
    border: 2px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    cursor: pointer;
    transition: border-color 120ms ease;
  }

  .block-thumb:hover {
    border-color: var(--color-text-muted);
  }

  .block-thumb.selected {
    border-color: var(--color-primary);
  }

  .block-thumb-tile {
    border-radius: 2px;
    overflow: hidden;
  }

  .block-name {
    font-size: 0.68rem;
    color: var(--color-text-muted);
    text-align: center;
    line-height: 1.2;
  }

  @media (max-width: 640px) {
    .preview-row {
      flex-direction: column;
    }
  }

  .save-bar {
    position: sticky;
    bottom: calc(var(--lt-chrome-bottom) + 0.5rem);
    z-index: 5;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    margin-top: 1rem;
    padding: 0.5rem 0.5rem 0.5rem 0.6rem;
    background: var(--color-glass);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 4px 16px var(--color-shadow);
  }

  .save-bar-tile {
    border-radius: 3px;
    border: 1px solid var(--color-border);
    overflow: hidden;
  }
</style>
