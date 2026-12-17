<script>
  /**
   * A patch's logo, in Patch Settings → Appearance
   * (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md).
   *
   * The file is resized here, before it is sent, so the original never
   * leaves the browser. A new logo waits for an instance admin; until then
   * only this patch's admins are shown it. Where it sits is a square of the
   * drafted block, placed with the block drafter's Logo tool and saved with
   * the appearance.
   *
   * The logo is bound to the page and not written back onto the patch the
   * page loaded: reloading that would re-seed the appearance draft beside
   * this and drop whatever the admin had not saved yet.
   */
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { fileToLogoPNG, LOGO_ACCEPT } from '../lib/logo.js';
  import PatchLogo from './PatchLogo.svelte';

  let { slug, node, logo = $bindable(null) } = $props();

  let busy = $state(false);
  let error = $state('');
  let fileInput = $state(null);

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
    One square logo. Place it in a block you draft, with the Logo tool.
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

  .logo-row {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
    align-items: flex-start;
  }

  .logo-empty {
    width: 96px;
    height: 96px;
    box-sizing: border-box;
    border: 1px dashed var(--color-border);
    border-radius: 17px;
  }

  .logo-controls {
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
</style>
