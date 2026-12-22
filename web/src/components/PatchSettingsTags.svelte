<script>
  /**
   * The Tags section of Patch Settings: the patch's picked tags in their
   * stored order (docs/adr/021), the Reorder link in the heading, and the
   * patch's own suggestions (docs/adr/114). Moved out of PatchSettingsInfo,
   * which is over its size ceiling; the heading styles are that page's,
   * repeated here as ShareLinkSettings repeats them.
   */
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import TagPicker from './TagPicker.svelte';
  import TagReorderLink from './TagReorderLink.svelte';

  let { slug, node = null, reload } = $props();

  // Tags, in the stored priority order. Edits save on change; the last
  // write wins, so an instance admin can seed tags and the patch admin's
  // later edit simply replaces them (docs/adr/021).
  let tags = $state([]);
  let savingTags = $state(false);
  let reorderingTags = $state(false);
  let tagsSynced = false;
  // Suggestions already waiting for review (docs/adr/114), sent only to this
  // patch's admins.
  let pendingTags = $derived(Array.isArray(node?.pending_tags) ? node.pending_tags : []);
  $effect(() => {
    if (node && !tagsSynced) {
      tags = Array.isArray(node.tags) ? [...node.tags] : [];
      tagsSynced = true;
    }
  });

  let tagsDirty = $derived(
    JSON.stringify(tags) !== JSON.stringify(Array.isArray(node?.tags) ? node.tags : [])
  );

  async function saveTags() {
    savingTags = true;
    try {
      // The server's replace-all is scoped to approved tags, so this cannot
      // delete a suggestion already waiting.
      await api(`nodes/${slug}`, { method: 'PATCH', body: { tags } });
      showToast('Tags saved', 'success');
      tagsSynced = false;
      reload();
    } catch (e) {
      showToast(e.message || 'Failed to save tags', 'error');
    } finally {
      savingTags = false;
    }
  }

  function resetTags() {
    tags = Array.isArray(node?.tags) ? [...node.tags] : [];
  }

  // Suggesting is sent at once, like withdrawing. It used to ride on Save
  // tags, and a suggestion made without saving never reached the queue
  // although its chip already looked like it was waiting there. Only
  // suggest_tags is sent, so unsaved picks stay unsaved. Errors go back to
  // the picker, which shows them under the field.
  async function suggestTag(name) {
    await api(`nodes/${slug}`, { method: 'PATCH', body: { suggest_tags: [name] } });
    showToast(`Suggested ${name}, sent for review`, 'success');
    reload();
  }

  // Taking a suggestion back is its own act, never a side effect of saving
  // the form (docs/adr/114).
  async function withdrawSuggestion(name) {
    try {
      await api(`nodes/${slug}/suggested-tags/${encodeURIComponent(name)}`, { method: 'DELETE' });
      showToast(`Withdrew ${name}`, 'success');
      reload();
    } catch (e) {
      showToast(e.message || 'Failed to withdraw', 'error');
    }
  }
</script>

<div class="links-section">
  <div class="links-header links-header-row">
    <span class="links-label">Tags</span>
    <TagReorderLink bind:on={reorderingTags} count={tags.length} disabled={savingTags} />
  </div>
  <p class="lt-muted tags-hint">
    Tags help people find this patch, and the quilt places patches with
    shared tags near each other. The first tag decides the default motif.
    {#if !isInstanceAdmin()}
      Missing a word? Suggest it, and an admin decides whether it joins the
      quilt's tags.
    {/if}
  </p>
  <TagPicker
    bind:selected={tags}
    bind:reordering={reorderingTags}
    onSuggest={suggestTag}
    pending={pendingTags}
    onWithdraw={withdrawSuggestion}
    disabled={savingTags}
  />
  {#if tagsDirty}
    <div class="lt-actions tags-actions">
      <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={saveTags} disabled={savingTags}>
        {savingTags ? 'Saving...' : 'Save tags'}
      </button>
      <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={resetTags} disabled={savingTags}>
        Cancel
      </button>
    </div>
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

  .tags-hint {
    font-size: 0.8rem;
    margin-bottom: 0.5rem;
  }

  .tags-actions {
    margin-top: 0.5rem;
  }
</style>
