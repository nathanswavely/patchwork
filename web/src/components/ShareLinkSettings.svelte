<script>
  // Patch Settings' Share link: the patch's own link, to put in a bio or
  // on a flyer, and the address at its end, which an admin can change
  // (docs/adr/2026-12-07-a-patch-can-change-its-address.md). The page moves
  // to the new address when it saves; the server keeps every old one
  // leading here, so nothing printed breaks.
  import { api } from '../lib/api.js';
  import { patchShareLink } from '../lib/links.js';
  import { followPatchSlug } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { getShortDomain } from '../stores/quilt.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import ShareLink from './ShareLink.svelte';

  let { slug, node = null } = $props();

  let editing = $state(false);
  let draft = $state('');
  let error = $state('');
  let saving = $state(false);
  // Everything in the share link before the slug, so the field reads as
  // the link it will make.
  let prefix = $derived.by(() => {
    const { text } = patchShareLink(slug, getShortDomain(), window.location.origin);
    return text.slice(0, text.length - slug.length);
  });

  function start() {
    draft = slug;
    error = '';
    editing = true;
  }

  function cancel() {
    editing = false;
    error = '';
  }

  // Typed the way a name is typed, kept the way an address is kept:
  // lowercase, a space becomes a hyphen. Anything else is left for the
  // server to name, rather than vanishing as it is typed.
  function tidy() {
    draft = draft.toLowerCase().replace(/\s+/g, '-');
  }

  async function save() {
    const next = draft.trim().replace(/^-+|-+$/g, '');
    if (!next || next === slug) {
      cancel();
      return;
    }
    saving = true;
    error = '';
    try {
      const updated = await api(`nodes/${slug}`, { method: 'PATCH', body: { slug: next } });
      editing = false;
      showToast('Address changed', 'success');
      // Memberships are keyed by slug, so the patch switcher and the
      // pending-request chips would otherwise still hold the old one.
      loadMemberships();
      followPatchSlug(slug, updated?.slug || next);
    } catch (e) {
      error = e.message || 'Failed to save';
    } finally {
      saving = false;
    }
  }
</script>

<div class="links-section">
  <div class="links-header links-header-row">
    <span class="links-label">Share link</span>
    {#if !editing}
      <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={start}>Change</button>
    {/if}
  </div>
  {#if editing}
    <form class="link-form" onsubmit={(e) => { e.preventDefault(); save(); }}>
      <label class="lt-label" for="patch-slug">Address</label>
      <div class="slug-row">
        <span class="slug-prefix" aria-hidden="true">{prefix}</span>
        <input
          id="patch-slug"
          type="text"
          class="lt-field slug-input"
          maxlength="60"
          autocapitalize="off"
          autocomplete="off"
          spellcheck="false"
          aria-describedby="patch-slug-hint{error ? ' patch-slug-error' : ''}"
          bind:value={draft}
          oninput={tidy}
        />
      </div>
      <p id="patch-slug-hint" class="lt-muted slug-hint">
        Old links will still work.
      </p>
      {#if error}
        <p id="patch-slug-error" class="lt-error-text slug-hint" role="alert">{error}</p>
      {/if}
      <div class="link-form-actions">
        <button type="submit" class="lt-btn lt-btn-primary lt-btn-sm" disabled={saving || !draft.trim()}>
          {saving ? 'Saving...' : 'Save'}
        </button>
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={cancel} disabled={saving}>
          Cancel
        </button>
      </div>
    </form>
  {:else}
    <ShareLink {slug} patchName={node?.name || ''} />
  {/if}
</div>

<style>
  /* The same section, header and form as the page's Links list above it. */
  .links-section {
    padding: 0.6rem 0;
    border-top: 1px solid var(--color-border);
  }

  .links-header {
    margin-bottom: 0.4rem;
  }

  .links-label {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--color-text-muted);
  }

  .links-header-row {
    min-height: var(--lt-target);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .link-form {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.75rem;
    border: 1px solid var(--color-text-muted);
    border-radius: var(--radius);
  }

  .link-form .lt-label {
    margin: 0;
  }

  .link-form-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }

  /* The address field reads as the link it makes: the fixed part of the
     share link, then the part being typed. On a phone the prefix stacks
     above the field rather than squeezing it. */
  .slug-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.4rem;
  }

  .slug-prefix {
    font-weight: 600;
    color: var(--color-text-muted);
    overflow-wrap: anywhere;
  }

  .slug-input {
    flex: 1 1 12rem;
    min-width: 0;
    font-weight: 600;
  }

  .slug-hint {
    margin: 0.25rem 0 0;
    font-size: 0.85rem;
  }
</style>
