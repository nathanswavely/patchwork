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

  let { slug = '', patchName = '' } = $props();

  let link = $derived(patchShareLink(slug, getShortDomain(), window.location.origin));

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
    a.download = `${slug}-qr.png`;
    a.click();
  }
</script>

<div class="share-link">
  <p class="share-url">{link.text}</p>
  <div class="share-actions">
    <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={copy}>Copy link</button>
    {#if canShare}
      <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={share}>Share</button>
    {/if}
    {#if !showQr}
      <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { showQr = true; }}>QR code</button>
    {/if}
  </div>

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
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={download}>Download QR code</button>
      {:else if qrFailed}
        <p class="lt-error-text">Couldn't draw the QR code.</p>
      {:else}
        <p class="lt-muted">Drawing the QR code...</p>
      {/if}
    </div>
  {/if}
</div>

<style>
  .share-url {
    margin: 0 0 0.6rem;
    font-weight: 600;
    overflow-wrap: anywhere;
    user-select: all;
  }

  .share-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .share-qr {
    margin-top: 1rem;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.6rem;
  }

  .qr {
    width: min(100%, 14rem);
    height: auto;
    border-radius: 4px;
  }
</style>
