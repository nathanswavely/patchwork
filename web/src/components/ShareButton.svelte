<script>
  /**
   * Share, where a reader can see it: on an event's page and on a patch's
   * cover. On a phone it hands the link straight to the share sheet; with
   * a mouse, or where the browser has no share sheet, it opens the dialog
   * that holds the link, Copy and the QR code (ShareLink).
   *
   * The link is the page's own and the same for everybody: no token, and
   * nothing records who shared or opened it
   * (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md).
   */
  import { Export } from 'phosphor-svelte';
  import { getShortDomain } from '../stores/quilt.svelte.js';
  import { patchShareLink } from '../lib/links.js';
  import Modal from './Modal.svelte';
  import ShareLink from './ShareLink.svelte';

  // `slug` shares a patch by its short link where the quilt has one;
  // `url` shares any other page as it stands. `cover` draws the bare icon
  // that rides a patch's cover beside the menu.
  let { slug = '', url = '', name = '', cover = false } = $props();

  let open = $state(false);

  let target = $derived(url || patchShareLink(slug, getShortDomain(), window.location.origin).url);

  // A share sheet is a phone's habit. A desktop browser may have one too,
  // and there the dialog's Copy is what people reach for.
  function sheetFirst() {
    return typeof navigator.share === 'function'
      && window.matchMedia('(pointer: coarse)').matches;
  }

  async function share() {
    if (!sheetFirst()) {
      open = true;
      return;
    }
    try {
      await navigator.share({ title: name, url: target });
    } catch (err) {
      // Dismissing the sheet rejects with AbortError and wants nothing.
      // Anything else means the sheet never came up, so the link is shown.
      if (err?.name !== 'AbortError') open = true;
    }
  }
</script>

{#if cover}
  <button type="button" class="share-cover" aria-label="Share" title="Share" onclick={share}>
    <Export size={20} weight="bold" />
  </button>
{:else}
  <button type="button" class="lt-btn lt-btn-sm lt-btn-secondary share-btn" onclick={share}>
    <Export size={14} weight="duotone" />
    Share
  </button>
{/if}

<Modal {open} label="Share {name || 'this page'}" onClose={() => { open = false; }}>
  {#snippet children()}
    <h2 class="share-title">Share {name || 'this page'}</h2>
    <ShareLink {slug} {url} patchName={name} label="Link to {name || 'this page'}" />
  {/snippet}
</Modal>

<style>
  .share-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
  }

  /* The overflow trigger's twin: same box, same colours on the fabric. */
  .share-cover {
    display: flex;
    align-items: center;
    justify-content: center;
    min-width: var(--lt-target);
    min-height: var(--lt-target);
    color: var(--color-on-fabric-muted);
    background: none;
    border: none;
    border-radius: var(--radius);
    cursor: pointer;
    transition: background 150ms ease, color 150ms ease;
  }

  .share-cover:hover {
    color: var(--color-on-fabric);
    background: var(--color-fabric-scrim-soft);
  }

  /* Left, and sized like the other dialogs' headings: the patch header
     centres its text and a modal declared inside it inherits that. */
  .share-title {
    font-size: 1.15rem;
    font-weight: 700;
    margin-bottom: 0.75rem;
    padding-right: 1.5rem;
    text-align: left;
  }
</style>
