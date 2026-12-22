<script>
  /**
   * A patch's link, to hand out: copy it, pass it to the phone's share
   * sheet, or show a QR code for a flyer
   * (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md).
   *
   * Where the quilt has a short domain the link is the short one. Either
   * way it is the same for everybody and records nothing: no token, no
   * count of who opened it. The QR code is drawn in this browser.
   */
  import { showToast } from '../stores/toast.svelte.js';
  import { getShortDomain } from '../stores/quilt.svelte.js';
  import { patchShareLink, qrModules, qrPath, QR_QUIET } from '../lib/links.js';

  // `url` hands in a link that is not the patch's own page: its invite link
  // (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md), which is never
  // shortened, because the short domain only redirects slugs.
  let { slug = '', patchName = '', url = '', label = '' } = $props();

  let link = $derived(
    url
      ? { url, text: url.replace(/^https?:\/\//, '') }
      : patchShareLink(slug, getShortDomain(), window.location.origin)
  );

  const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function';

  // The code for the link it was drawn for; a different slug starts over.
  let qr = $state(null);
  let qrFailed = $state(false);
  let showQr = $state(false);
  $effect(() => {
    const url = link.url;
    if (!showQr) return;
    qr = null;
    qrFailed = false;
    qrModules(url).then(
      (rows) => { if (url === link.url) qr = rows; },
      () => { qrFailed = true; },
    );
  });

  let qrSize = $derived(qr ? qr.length + QR_QUIET * 2 : 0);

  async function copy() {
    try {
      await navigator.clipboard.writeText(link.url);
      showToast('Copied');
    } catch {
      showToast("Couldn't copy. Select it and copy by hand.", 'error');
    }
  }

  async function share() {
    try {
      await navigator.share({ title: patchName, url: link.url });
    } catch {
      // Dismissing the share sheet rejects too; neither is worth a toast.
    }
  }

  // A PNG, because that is what a flyer template and a story both take.
  function download() {
    if (!qr) return;
    const scale = Math.ceil(1024 / qrSize);
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = qrSize * scale;
    const ctx = canvas.getContext('2d');
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.fillStyle = '#000000';
    qr.forEach((row, r) => row.forEach((dark, c) => {
      if (dark) ctx.fillRect((c + QR_QUIET) * scale, (r + QR_QUIET) * scale, scale, scale);
    }));
    const a = document.createElement('a');
    a.href = canvas.toDataURL('image/png');
    a.download = `${slug || 'link'}-qr.png`;
    a.click();
  }
</script>

<div class="share-link">
  <div class="share-row">
    <input
      class="lt-field share-url"
      type="text"
      readonly
      value={link.text}
      aria-label={label || `Link to ${patchName || 'this patch'}`}
      onfocus={(e) => e.currentTarget.select()}
    />
    <button type="button" class="lt-btn lt-btn-primary" onclick={copy}>Copy</button>
  </div>
  {#if canShare || !showQr}
    <div class="share-actions">
      {#if canShare}
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={share}>Share</button>
      {/if}
      {#if !showQr}
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { showQr = true; }}>QR code</button>
      {/if}
    </div>
  {/if}

  {#if showQr}
    <div class="share-qr">
      {#if qr}
        <!-- Black on white whatever the theme: a scanner reads contrast,
             not the palette. -->
        <svg
          class="qr"
          viewBox="0 0 {qrSize} {qrSize}"
          role="img"
          aria-label="QR code for {link.text}"
          shape-rendering="crispEdges"
        >
          <rect width={qrSize} height={qrSize} fill="#ffffff" />
          <path d={qrPath(qr)} fill="#000000" />
        </svg>
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={download}>Download</button>
      {:else if qrFailed}
        <p class="lt-error-text">Something went wrong</p>
      {/if}
    </div>
  {/if}
</div>

<style>
  /* Its own alignment: the patch header centres its text, and a modal
     declared inside it inherits that. */
  .share-link {
    text-align: left;
  }

  .share-row {
    display: flex;
    gap: 0.5rem;
    align-items: stretch;
  }

  .share-url {
    flex: 1;
    font-weight: 600;
    text-overflow: ellipsis;
  }

  .share-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.6rem;
  }

  /* The code sits centred on its own card, the download under it. */
  .share-qr {
    margin-top: 1rem;
    padding: 1rem;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
  }

  .share-qr p {
    margin: 0;
  }

  .qr {
    width: min(100%, 13rem);
    height: auto;
    border-radius: 4px;
  }
</style>
