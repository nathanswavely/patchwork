<script>
  /**
   * The markup a patch pastes into its own website to show its upcoming
   * public events (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md).
   * Offered in Patch Settings and nowhere else: it is for whoever runs the
   * patch's site. The caller shows it only for a public patch, since the
   * framed page answers for no other.
   */
  import { showToast } from '../stores/toast.svelte.js';
  import { identityColorForPatch } from '../lib/quiltTheme.js';
  import { embedSnippet, embedUrl } from '../lib/embed.js';

  let { slug = '', node = null } = $props();

  // Light unless chosen otherwise: most sites are light whatever the
  // visitor's own setting, and a dark box on a light page reads as broken.
  let theme = $state('light');
  let options = $derived({ theme, accent: node ? identityColorForPatch(node) : '' });
  let snippet = $derived(embedSnippet(window.location.origin, slug, node?.name || '', options));
  let preview = $derived(embedUrl(window.location.origin, slug, options));

  let field;
  async function copy() {
    try {
      await navigator.clipboard.writeText(snippet);
      showToast('Copied');
    } catch {
      field?.select();
      showToast("Couldn't copy. Select it and copy by hand.", 'error');
    }
  }
</script>

<div class="embed">
  <p class="lt-muted embed-hint">
    Paste this into your site's HTML to show this patch's upcoming public events there.
    It runs no script and sets no cookie.
  </p>
  <textarea
    bind:this={field}
    class="lt-field embed-code"
    readonly
    rows="5"
    aria-label="Embed code"
    onfocus={(e) => e.currentTarget.select()}
  >{snippet}</textarea>
  <div class="embed-actions">
    <label class="embed-theme">
      <span>Colors</span>
      <select class="lt-field" bind:value={theme}>
        <option value="light">Light</option>
        <option value="dark">Dark</option>
        <option value="">Match the visitor</option>
      </select>
    </label>
    <a class="lt-btn lt-btn-secondary lt-btn-sm" href={preview} target="_blank" rel="noopener">Preview</a>
    <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={copy}>Copy</button>
  </div>
</div>

<style>
  .embed-hint {
    font-size: 0.8rem;
    margin: 0 0 0.5rem;
  }

  .embed-code {
    width: 100%;
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 0.75rem;
    resize: vertical;
  }

  .embed-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }

  .embed-theme {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-right: auto;
    font-size: 0.8rem;
  }

  .embed-theme select {
    width: auto;
  }
</style>
