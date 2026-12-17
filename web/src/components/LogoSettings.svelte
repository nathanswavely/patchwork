<script>
  /**
   * A patch's logo, in Patch Settings → Appearance
   * (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md).
   *
   * The file is resized here, before it is sent, so the original never
   * leaves the browser. A new logo waits for an instance admin; until then
   * only this patch's admins are shown it. The colour the tile prints in is
   * saved the moment it is picked and is not reviewed again.
   *
   * The logo is held here and not written back onto the patch the page
   * loaded: reloading that would re-seed the appearance draft beside this
   * and drop whatever the admin had not saved yet.
   */
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { fileToLogoPNG, logoPrintURL, logoPrintHex, LOGO_ACCEPT, LOGO_TILE_SHARE } from '../lib/logo.js';
  import PatchLogo from './PatchLogo.svelte';
  import TilePreview from './TilePreview.svelte';

  let { slug, node, block, palette, rotation = 0 } = $props();

  const PREVIEW = 120;

  let logo = $state(null);
  let seededFor = '';
  $effect(() => {
    if (node?.id && seededFor !== node.id) {
      logo = node.logo || null;
      seededFor = node.id;
    }
  });

  let busy = $state(false);
  let error = $state('');
  let fileInput = $state(null);

  let slots = $derived(palette?.slots || []);
  // White, black, then the patch's own fabrics.
  let prints = $derived([
    { value: 'white', name: 'White' },
    { value: 'black', name: 'Black' },
    ...slots.map((_, i) => ({ value: String(i), name: `Fabric ${i + 1}` })),
  ]);

  async function send(body, done) {
    busy = true;
    error = '';
    try {
      const res = await api(`nodes/${slug}/logo`, { method: 'PUT', body });
      logo = res?.logo || null;
      if (done) showToast(done, 'success');
    } catch (e) {
      error = e.message || 'Could not save the logo';
    } finally {
      busy = false;
    }
  }

  async function pick(e) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = '';
    if (!file) return;
    error = '';
    let png;
    try {
      png = await fileToLogoPNG(file);
    } catch (err) {
      error = err.message || 'That image could not be read.';
      return;
    }
    await send({ png }, 'Logo sent for review');
  }

  async function remove() {
    busy = true;
    error = '';
    try {
      await api(`nodes/${slug}/logo`, { method: 'DELETE' });
      logo = null;
      showToast('Logo removed', 'success');
    } catch (e) {
      error = e.message || 'Could not remove the logo';
    } finally {
      busy = false;
    }
  }
</script>

<div class="logo-settings">
  <span class="logo-label">Logo</span>
  <p class="logo-hint lt-muted">
    One square logo, shown on this patch's page and printed on its tile.
  </p>

  <div class="logo-row">
    {#if logo}
      <PatchLogo {logo} name={node?.name || ''} size={96} />
    {:else}
      <span class="logo-empty" aria-hidden="true"></span>
    {/if}
    <div class="logo-controls">
      <div class="logo-buttons">
        <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => fileInput?.click()} disabled={busy}>
          {logo ? 'Replace logo' : 'Choose logo'}
        </button>
        {#if logo}
          <button class="lt-btn lt-btn-ghost lt-btn-sm" onclick={remove} disabled={busy}>Remove</button>
        {/if}
        <input
          bind:this={fileInput}
          type="file"
          accept={LOGO_ACCEPT.join(',')}
          class="logo-file"
          aria-label="Logo image"
          onchange={pick}
        />
      </div>
      <p class="lt-muted logo-note">PNG, JPEG or WebP. It is resized to 256 × 256 before it is sent.</p>
      {#if logo?.status === 'pending'}
        <p class="logo-note">
          <span class="badge logo-pending">Waiting for review</span>
          <span class="lt-muted">Only this patch's admins see it until a steward approves it.</span>
        </p>
      {/if}
      {#if error}<p class="lt-error-text logo-note" role="alert">{error}</p>{/if}
    </div>
  </div>

  {#if logo}
    <div class="logo-print">
      <div class="logo-tile" style="width: {PREVIEW}px; height: {PREVIEW}px">
        <TilePreview {block} {palette} {rotation} size={PREVIEW} label="Tile with the logo printed on it" />
        <img
          class="logo-tile-print"
          src={logoPrintURL(logo, slots)}
          alt=""
          style="width: {LOGO_TILE_SHARE * 100}%; height: {LOGO_TILE_SHARE * 100}%"
        />
      </div>
      <div class="logo-print-controls">
        <span class="logo-print-label" id="logo-print-label">Print on the tile in</span>
        <div class="logo-swatches" role="radiogroup" aria-labelledby="logo-print-label">
          {#each prints as p (p.value)}
            <button
              class="logo-swatch"
              class:selected={logo.print === p.value}
              role="radio"
              aria-checked={logo.print === p.value}
              aria-label={p.name}
              title={p.name}
              style="background: #{logoPrintHex(p.value, slots)}"
              disabled={busy}
              onclick={() => { if (logo.print !== p.value) send({ print: p.value }); }}
            ></button>
          {/each}
        </div>
        <p class="lt-muted logo-note">A small tile shows the motif alone.</p>
      </div>
    </div>
  {/if}
</div>

<style>
  .logo-settings {
    padding: 0.75rem 0;
    border-top: 1px solid var(--color-border);
  }

  .logo-label {
    display: block;
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--color-text-muted);
    margin-bottom: 0.6rem;
  }

  .logo-hint {
    font-size: 0.78rem;
    margin: -0.35rem 0 0.6rem;
  }

  .logo-row,
  .logo-print {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
    align-items: flex-start;
  }

  .logo-print {
    margin-top: 1rem;
  }

  .logo-empty {
    width: 96px;
    height: 96px;
    box-sizing: border-box;
    border: 1px dashed var(--color-border);
    border-radius: 17px;
  }

  .logo-controls,
  .logo-print-controls {
    flex: 1;
    min-width: 14rem;
  }

  .logo-buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-bottom: 0.5rem;
  }

  .logo-file {
    position: absolute;
    width: 1px;
    height: 1px;
    opacity: 0;
    pointer-events: none;
  }

  .logo-note {
    font-size: 0.78rem;
    margin: 0 0 0.4rem;
  }

  .logo-pending {
    margin-right: 0.35rem;
  }

  .logo-tile {
    position: relative;
    flex: none;
  }

  .logo-tile-print {
    position: absolute;
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
    pointer-events: none;
  }

  .logo-print-label {
    display: block;
    font-size: 0.82rem;
    margin-bottom: 0.4rem;
  }

  .logo-swatches {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-bottom: 0.5rem;
  }

  .logo-swatch {
    width: 28px;
    height: 28px;
    padding: 0;
    border-radius: 50%;
    border: 1px solid var(--color-border);
    cursor: pointer;
  }

  .logo-swatch.selected {
    outline: 2px solid var(--color-primary);
    outline-offset: 2px;
  }
</style>
