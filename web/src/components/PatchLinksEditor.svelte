<script>
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { ArrowUp, ArrowDown, PencilSimple, Plus } from 'phosphor-svelte';
  import ConfirmAction from './ConfirmAction.svelte';
  import { moved, linkHost, MAX_LINKS, MAX_LINK_LABEL } from '../lib/links.js';

  let { slug, node, onChanged } = $props();

  // Links state (managed separately since InlineEdit doesn't handle arrays)
  let links = $state([]);
  let addingLink = $state(false);
  let editingLink = $state(-1);
  // Reorder mode: the rows show arrows and nothing opens.
  let reordering = $state(false);
  let newLinkUrl = $state('');
  let newLinkLabel = $state('');
  let savingLinks = $state(false);

  // Sync links from node data
  $effect(() => {
    if (node?.links) {
      links = Array.isArray(node.links) ? node.links.map(l => ({ ...l })) : [];
    } else {
      links = [];
    }
  });

  // Every change to the list is one PATCH of the whole list: the order of
  // the array is the order of the buttons on the patch's page
  // (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md).
  async function saveLinks(updatedLinks, done) {
    savingLinks = true;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { links: updatedLinks } });
      links = updatedLinks;
      showToast(done, 'success');
      onChanged();
      return true;
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
      return false;
    } finally {
      savingLinks = false;
    }
  }

  // Removing is offered inside the open form, so it closes the form.
  async function removeLink(index) {
    if (await saveLinks(links.filter((_, i) => i !== index), 'Link removed')) {
      cancelLinkForm();
      if (links.length < 2) reordering = false;
    }
  }

  function moveLink(index, by) {
    const next = moved(links, index, by);
    if (next === links) return;
    return saveLinks(next, 'Saved');
  }

  // The one form adds a link and edits one; editingLink is the index being
  // edited, or -1 for a new link.
  function startAddLink() {
    reordering = false;
    editingLink = -1;
    newLinkUrl = '';
    newLinkLabel = '';
    addingLink = true;
  }

  function startEditLink(index) {
    editingLink = index;
    newLinkUrl = links[index].url;
    newLinkLabel = links[index].label || '';
    addingLink = true;
  }

  function cancelLinkForm() {
    addingLink = false;
    editingLink = -1;
    newLinkUrl = '';
    newLinkLabel = '';
  }

  async function addLink() {
    if (!newLinkUrl.trim()) return;
    const entry = { url: newLinkUrl.trim(), label: newLinkLabel.trim() };
    const editing = editingLink >= 0;
    const updatedLinks = editing
      ? links.map((l, i) => (i === editingLink ? entry : l))
      : [...links, entry];
    if (await saveLinks(updatedLinks, editing ? 'Saved' : 'Link added')) cancelLinkForm();
  }
</script>

<!-- Links section. The editor shows the buttons the way the patch's
     page draws them, so what an admin arranges is what a visitor gets
     (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). Tapping a
     button opens its two fields in place. Reordering is its own mode:
     it is the rare act, and keeping its arrows out of the ordinary rows
     leaves each row one button. -->
<div class="links-section">
  <div class="links-header links-header-row">
    <span class="links-label">Links</span>
    {#if links.length > 1 && !addingLink}
      <button
        type="button"
        class="lt-btn lt-btn-sm"
        class:lt-btn-secondary={!reordering}
        class:lt-btn-primary={reordering}
        aria-pressed={reordering}
        onclick={() => { reordering = !reordering; }}
      >{reordering ? 'Done' : 'Reorder'}</button>
    {/if}
  </div>
  {#snippet linkForm()}
    <div class="link-form">
      <label class="lt-label" for="link-label">Label</label>
      <input
        id="link-label"
        type="text"
        class="lt-field link-input"
        maxlength={MAX_LINK_LABEL}
        bind:value={newLinkLabel}
      />
      <label class="lt-label" for="link-url">Address</label>
      <input
        id="link-url"
        type="url"
        class="lt-field link-input"
        placeholder="https://..."
        bind:value={newLinkUrl}
      />
      <div class="link-form-actions">
        <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={addLink} disabled={savingLinks || !newLinkUrl.trim()}>
          {savingLinks ? 'Saving...' : 'Save'}
        </button>
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={cancelLinkForm} disabled={savingLinks}>
          Cancel
        </button>
        {#if editingLink >= 0}
          <span class="link-form-remove">
            <ConfirmAction
              label="Remove"
              confirmLabel="Remove"
              variant="danger"
              disabled={savingLinks}
              onConfirm={() => removeLink(editingLink)}
            />
          </span>
        {/if}
      </div>
    </div>
  {/snippet}

  {#if links.length > 0}
    <ul class="links-list">
      {#each links as link, i}
        <li class="links-item">
          {#if addingLink && editingLink === i}
            {@render linkForm()}
          {:else if reordering}
            <span class="lt-btn lt-btn-secondary link-preview link-preview-still">{link.label || linkHost(link.url)}</span>
            <button
              type="button"
              class="lt-btn lt-btn-secondary link-move"
              aria-label="Move {link.label || linkHost(link.url)} up"
              disabled={savingLinks || i === 0}
              onclick={() => moveLink(i, -1)}
            ><ArrowUp size={16} /></button>
            <button
              type="button"
              class="lt-btn lt-btn-secondary link-move"
              aria-label="Move {link.label || linkHost(link.url)} down"
              disabled={savingLinks || i === links.length - 1}
              onclick={() => moveLink(i, 1)}
            ><ArrowDown size={16} /></button>
          {:else}
            <button
              type="button"
              class="lt-btn lt-btn-secondary link-preview"
              aria-label="Edit {link.label || linkHost(link.url)}"
              disabled={savingLinks}
              onclick={() => startEditLink(i)}
            >
              <span class="link-preview-text">{link.label || linkHost(link.url)}</span>
              <PencilSimple size={16} class="link-preview-pencil" />
            </button>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if addingLink && editingLink === -1}
    {@render linkForm()}
  {:else if !reordering && links.length < MAX_LINKS}
    <button type="button" class="link-add" onclick={startAddLink} disabled={savingLinks}>
      <Plus size={16} /> Add link
    </button>
  {/if}
</div>

<style>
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

  .links-list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .links-item {
    display: flex;
    align-items: stretch;
    gap: 0.4rem;
  }

  /* The button as the patch's page draws it (PatchProfileGlimpses'
     .link-button), with a pencil at its end saying it opens. The text is
     centred in the whole button, so the pencil is placed, not flowed. */
  .link-preview {
    position: relative;
    flex: 1;
    min-width: 0;
    display: flex;
    justify-content: center;
    text-align: center;
    white-space: normal;
    overflow-wrap: anywhere;
    padding-left: 2.25rem;
    padding-right: 2.25rem;
  }

  .link-preview :global(.link-preview-pencil) {
    position: absolute;
    right: 0.75rem;
    top: 50%;
    transform: translateY(-50%);
    color: var(--color-text-muted);
  }

  /* In reorder mode the button is a picture of itself. */
  .link-preview-still {
    cursor: default;
    padding-left: 0.75rem;
    padding-right: 0.75rem;
  }

  .link-move {
    flex: none;
    padding-left: 0.7rem;
    padding-right: 0.7rem;
  }

  .link-add {
    display: flex;
    width: 100%;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    margin-top: 0.5rem;
    min-height: var(--lt-target);
    padding: 0.5rem 0.75rem;
    font: inherit;
    font-weight: 600;
    color: var(--color-text-muted);
    background: none;
    border: 1.5px dashed var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
  }

  .link-add:hover:not(:disabled) {
    color: var(--color-text);
    border-color: var(--color-text-muted);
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

  .links-list + .link-form {
    margin-top: 0.5rem;
  }

  .link-form .lt-label {
    margin: 0;
  }

  .link-form .lt-label:not(:first-child) {
    margin-top: 0.35rem;
  }

  .link-form-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }

  .link-form-remove {
    margin-left: auto;
  }

  .link-input {
    width: 100%;
  }
</style>
