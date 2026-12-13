<script>
  /**
   * The quilt icon (docs/adr/043), drafted in the block drafter the way a
   * patch draws its tile. Owns the draft and its two writes; the parent
   * keeps the loaded settings and is told the saved icon.
   */
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { applyIdentityChange } from '../stores/quilt.svelte.js';
  import TilePreview from './TilePreview.svelte';
  import BlockDrafter from './BlockDrafter.svelte';
  import { isNarrow } from '../stores/viewport.svelte.js';

  let { icon, starters, onicon } = $props();

  // Icon (docs/adr/043): drafted in the block drafter, like a patch tile.
  let iconDraft = $state({ grid: 3, seams: [], colors: {} });
  let iconBundle = $state(['#039BE6', '#F2EEE4']);
  let iconSeed = $state('');
  let savingIcon = $state(false);

  let iconDirty = $derived(JSON.stringify(currentIconDesign()) !== iconSeed);

  function currentIconDesign() {
    return { block: iconDraft, bundle: iconBundle };
  }

  // JSON round-trip, not structuredClone: what comes back from the API is
  // already wrapped in state proxies, which structuredClone refuses.
  function seedIcon(icon) {
    iconDraft = JSON.parse(JSON.stringify({ grid: 3, seams: [], colors: {}, ...(icon?.design?.block || {}) }));
    if (icon?.design?.bundle?.length) iconBundle = [...icon.design.bundle];
    iconSeed = JSON.stringify(currentIconDesign());
  }

  // The fabrics the icon draws with. Slot zero is the quilt's own color;
  // the last fabric is the ground, matching what the server renders.
  let iconPalette = $derived.by(() => {
    const b = iconBundle.length ? iconBundle : ['#039BE6', '#F2EEE4'];
    return { primary: b[0], secondary: b[1] || b[0], bg: b[b.length - 1], slots: [...b] };
  });

  const ICON_PREVIEW = 64;
  const STARTER_THUMB = 44;


  function startFrom(starter) {
    iconDraft = JSON.parse(JSON.stringify({ seams: [], colors: {}, ...starter.block }));
  }

  async function saveIcon() {
    savingIcon = true;
    try {
      const res = await api('admin/settings', {
        method: 'PATCH',
        body: { icon_design: currentIconDesign() },
      });
      onicon(res.icon);
      iconSeed = JSON.stringify(currentIconDesign());
      applyIdentityChange();
      showToast('Quilt icon saved', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save the icon', 'error');
    }
    savingIcon = false;
  }

  async function resetIcon() {
    savingIcon = true;
    try {
      const res = await api('admin/settings', { method: 'PATCH', body: { icon_design: null } });
      onicon(res.icon);
      seedIcon(res.icon);
      applyIdentityChange();
      showToast('Quilt icon reset', 'info');
    } catch (e) {
      showToast(e.message || 'Failed to reset the icon', 'error');
    }
    savingIcon = false;
  }

  seedIcon(untrack(() => icon));
</script>

<div class="settings-card">
  <p class="section-desc">
    Represents this quilt in the quilt switcher and in other people's Connected Quilts.
    Draft it here, in the same drafter patches use for their tiles.
  </p>

  <div class="icon-current">
    <div class="icon-preview">
      <TilePreview block={iconDraft} palette={iconPalette} size={ICON_PREVIEW} label="Quilt icon preview" />
    </div>
    <div class="icon-meta">
      <span class="icon-kind">
        {#if icon.chosen}
          Drafted for this quilt.
        {:else}
          Assigned from the quilt's name. Draft your own below.
        {/if}
      </span>
      <div class="icon-actions">
        <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={saveIcon} disabled={savingIcon || !iconDirty}>
          {savingIcon ? 'Saving…' : 'Save icon'}
        </button>
        {#if icon.chosen}
          <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={resetIcon} disabled={savingIcon}>
            Reset icon
          </button>
        {/if}
      </div>
    </div>
  </div>

  <div class="starter-picker">
    <span class="lt-label">Start from a block</span>
    <div class="starter-grid">
      {#each starters as starter (starter.key)}
        <button class="starter-option" onclick={() => startFrom(starter)} title={starter.name}>
          <span class="starter-tile">
            <TilePreview block={starter.block} palette={iconPalette} size={STARTER_THUMB} label={starter.name} />
          </span>
          <span class="starter-name">{starter.name}</span>
        </button>
      {/each}
    </div>
    <span class="lt-hint">Starting over replaces what's on the canvas. Nothing is saved until you save.</span>
  </div>

  <BlockDrafter bind:draft={iconDraft} bind:bundle={iconBundle} previewLabel="in the switcher" />

  <!-- On a phone "Save icon" above sits a long scroll from the drafter.
       Once there is a change, the same button follows the drafting. -->
  {#if isNarrow() && iconDirty}
    <div class="icon-save-bar">
      <button class="lt-btn lt-btn-primary" onclick={saveIcon} disabled={savingIcon || !iconDirty}>
        {savingIcon ? 'Saving…' : 'Save icon'}
      </button>
    </div>
  {/if}
</div>

<style>
  .settings-card {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .section-desc {
    font-size: 0.88rem;
    color: var(--color-text-muted);
    line-height: 1.5;
  }

  .icon-current {
    display: flex;
    align-items: center;
    gap: 1rem;
  }

  .icon-preview {
    border: 2px solid var(--lt-thread, var(--color-border));
    border-radius: 4px;
    flex-shrink: 0;
    overflow: hidden;
  }

  .icon-meta {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.5rem;
  }

  .icon-kind {
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }

  .icon-actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .starter-picker {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .starter-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(84px, 1fr));
    gap: 0.5rem;
  }

  .starter-option {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.3rem;
    padding: 0.6rem 0.25rem;
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: border-color 120ms ease;
  }

  .starter-option:hover {
    border-color: var(--color-primary);
  }

  .starter-tile {
    border-radius: 2px;
    overflow: hidden;
  }

  .starter-name {
    font-size: 0.7rem;
    color: var(--color-text-muted);
    word-break: break-word;
    text-align: center;
  }

  .icon-save-bar {
    position: sticky;
    bottom: calc(var(--lt-chrome-bottom) + 0.5rem);
    z-index: 5;
    display: flex;
    justify-content: flex-end;
    margin-top: 0.75rem;
    padding: 0.5rem;
    background: var(--color-glass);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 4px 16px var(--color-shadow);
  }
</style>
