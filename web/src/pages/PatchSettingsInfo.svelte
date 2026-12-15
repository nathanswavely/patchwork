<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import InlineEdit from '../components/InlineEdit.svelte';
  import TagPicker from '../components/TagPicker.svelte';
  import AIUseQuestion from '../components/AIUseQuestion.svelte';
  import AIWorkQuestion from '../components/AIWorkQuestion.svelte';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import { getAiDisclosure } from '../stores/quilt.svelte.js';
  import ShareLinkSettings from '../components/ShareLinkSettings.svelte';
  import EmbedSnippet from '../components/EmbedSnippet.svelte';
  import PatchLinksEditor from '../components/PatchLinksEditor.svelte';
  import PatchLocationSection from '../components/PatchLocationSection.svelte';
  import PatchVisibilityAndPolicy from '../components/PatchVisibilityAndPolicy.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);
  let currentVisibility = $derived(node?.visibility || 'public');
  // The rules editor is a member's page, gated on a role in this patch
  // (RulesProposalEditor). An instance admin holding no role here reaches
  // Settings but not that, so they are told where it is rather than sent
  // to a refusal.
  let isPatchAdmin = $derived(patch.value.membershipRole === 'admin');

  // Tags, in the stored priority order. Edits save on change; the last
  // write wins, so an instance admin can seed tags and the patch admin's
  // later edit simply replaces them (docs/adr/021).
  let tags = $state([]);
  let savingTags = $state(false);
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
      patch.value.reload();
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
    patch.value.reload();
  }

  // Taking a suggestion back is its own act, never a side effect of saving
  // the form (docs/adr/114).
  async function withdrawSuggestion(name) {
    try {
      await api(`nodes/${slug}/suggested-tags/${encodeURIComponent(name)}`, { method: 'DELETE' });
      showToast(`Withdrew ${name}`, 'success');
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to withdraw', 'error');
    }
  }

  // The adder's credit (docs/adr/2026-12-05-credit-is-for-adding-never-for-
  // owning.md, decision 6). It is the only place added_by_hidden is sent: the
  // rest of this page patches the fields it owns, so a save elsewhere never
  // resets it.
  // Only once it is claimed: an unclaimed patch names its adder to every
  // visitor, and there is no owner yet whose choice this would be.
  let addedBy = $derived(patch.value.isUnclaimed ? null : patch.value.addedBy);
  let savingAddedBy = $state(false);
  async function saveAddedByHidden(value) {
    savingAddedBy = true;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { added_by_hidden: value } });
      showToast('Saved', 'success');
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingAddedBy = false;
    }
  }

  async function saveField(field, newValue) {
    await api(`nodes/${slug}`, { method: 'PATCH', body: { [field]: newValue } });
    showToast('Saved', 'success');
    patch.value.reload();
  }

  // Whether AI wrote the description
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Saved on pick,
  // and sent again with every description edit so the two stay together; on
  // a quilt that requires an answer, the description will not save without
  // one.
  let descAiUse = $state(null);
  async function saveDescription(value) {
    const aiMissing = aiAnswerMissing(getAiDisclosure(), descAiUse);
    if (aiMissing) throw new Error(aiMissing);
    await api(`nodes/${slug}`, {
      method: 'PATCH',
      body: { description: value, ai_use: aiField(getAiDisclosure(), descAiUse) },
    });
    showToast('Saved', 'success');
    patch.value.reload();
  }
  async function saveDescAiUse(value) {
    try {
      await saveField('ai_use', value);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
  }

  // The patch-level declaration (decision 6). Saved on pick, and changing
  // it is audited, so a patch cannot quietly drop the badge.
  let savingAiWork = $state(false);
  async function saveAiWork(value) {
    savingAiWork = true;
    try {
      await saveField('ai_work', value);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingAiWork = false;
    }
  }

  // The image pair (docs/adr/007). Seeded from the node and sent in one PATCH,
  // because neither half is valid without the other.
  let imageUrl = $state('');
  let imageAlt = $state('');
  // Whether AI made the image, asked beside its description
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md, decision 3) and
  // saved with the pair.
  let imageAi = $state(null);
  let imageSeeded = $state('');
  let savingImage = $state(false);
  let imageError = $state('');

  $effect(() => {
    if (node?.id && imageSeeded !== node.id) {
      imageUrl = node.image_url || '';
      imageAlt = node.image_alt || '';
      imageAi = node.image_ai ?? null;
      descAiUse = node.ai_use ?? null;
      imageSeeded = node.id;
    }
  });

  let imageDirty = $derived(
    imageUrl.trim() !== (node?.image_url || '') ||
      imageAlt.trim() !== (node?.image_alt || '') ||
      (imageUrl.trim() !== '' && (imageAi ?? null) !== (node?.image_ai ?? null))
  );

  async function saveImage() {
    const aiMissing = imageUrl.trim() ? aiAnswerMissing(getAiDisclosure(), imageAi) : '';
    if (aiMissing) {
      imageError = aiMissing;
      return;
    }
    savingImage = true;
    imageError = '';
    try {
      await api(`nodes/${slug}`, {
        method: 'PATCH',
        body: {
          image_url: imageUrl.trim(),
          image_alt: imageAlt.trim(),
          // A removed image takes its answer with it.
          image_ai: aiField(getAiDisclosure(), imageUrl.trim() ? imageAi : null),
        },
      });
      showToast('Saved', 'success');
      patch.value.reload();
    } catch (e) {
      imageError = e.message || 'Could not save the image';
    } finally {
      savingImage = false;
    }
  }

  // Event suggestions switch (docs/adr/026): whether non-members can
  // suggest events to this patch for admin review.
  let savingSuggestions = $state(false);
  async function saveSuggestions(enabled) {
    savingSuggestions = true;
    try {
      await saveField('accept_event_suggestions', enabled);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingSuggestions = false;
    }
  }

  // Whether the organisation says it is a nonprofit (#448). A field and not
  // a tag: tags place patches and draw motifs (docs/adr/021), and a legal
  // structure says nothing about who a patch is like.
  let savingNonprofit = $state(false);
  async function saveNonprofit(value) {
    savingNonprofit = true;
    try {
      await saveField('nonprofit', value);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingNonprofit = false;
    }
  }

  // The moved-to pointer (docs/adr/090). Its own block rather than an
  // InlineEdit, because it needs a sentence saying what setting it does to
  // the patch, and because clearing it is a real act somebody will want.
  let movedTo = $state('');
  let movedSeeded = $state('');
  let savingMoved = $state(false);
  let movedError = $state('');

  $effect(() => {
    if (node?.id && movedSeeded !== node.id) {
      movedTo = node.moved_to || '';
      movedSeeded = node.id;
    }
  });

  let movedDirty = $derived(movedTo.trim() !== (node?.moved_to || ''));

  async function saveMovedTo(value) {
    savingMoved = true;
    movedError = '';
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { moved_to: value } });
      showToast('Saved', 'success');
      movedSeeded = '';
      patch.value.reload();
    } catch (e) {
      movedError = e.message || 'Could not save that link';
    } finally {
      savingMoved = false;
    }
  }

  // When the group started (docs/adr/098). A date input rather than an
  // InlineEdit, which has no date type. Blank means the group started with
  // its patch; a date means it predates it, and the voting tenure the patch
  // may require is capped at that age.
  let foundedAt = $state('');
  let foundedSeeded = $state('');
  let savingFounded = $state(false);
  let foundedError = $state('');
  const today = new Date().toISOString().slice(0, 10);

  $effect(() => {
    if (node?.id && foundedSeeded !== node.id) {
      foundedAt = node.founded_at || '';
      foundedSeeded = node.id;
    }
  });

  let foundedDirty = $derived(foundedAt !== (node?.founded_at || ''));

  async function saveFoundedAt(value) {
    savingFounded = true;
    foundedError = '';
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { founded_at: value } });
      showToast('Saved', 'success');
      foundedSeeded = '';
      patch.value.reload();
    } catch (e) {
      foundedError = e.message || 'Could not save that date';
    } finally {
      savingFounded = false;
    }
  }
</script>

<div class="settings-info">
  <InlineEdit
    label="Name"
    value={node?.name || ''}
    type="text"
    onSave={(v) => saveField('name', v)}
    placeholder="Patch name"
  />

  <InlineEdit
    label="Description"
    value={node?.description || ''}
    type="textarea"
    onSave={saveDescription}
    placeholder="Describe this patch"
  />
  {#if getAiDisclosure() !== 'off'}
    <div class="ai-section">
      <AIUseQuestion bind:value={descAiUse} onchange={saveDescAiUse} legend="Did you use AI to write the description?" />
    </div>
  {/if}

  <PatchLocationSection
    {slug}
    {node}
    {isPatchAdmin}
    onSaveField={saveField}
    onChanged={() => patch.value.reload()}
  />

  <InlineEdit
    label="Website"
    value={node?.website || ''}
    type="text"
    onSave={(v) => saveField('website', v)}
    placeholder="https://..."
  />

  <!-- When the group started (docs/adr/098). Its own field because the
       voting tenure a patch may require is capped at its age, and a group
       older than its patch should be able to say so. -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Founded</span>
    </div>
    <input
      class="lt-field founded-input"
      type="date"
      max={today}
      bind:value={foundedAt}
      disabled={savingFounded}
    />
    <p class="lt-muted tags-hint">
      When this group started, if it predates its patch. Voting tenure is never
      required to be longer than the group has existed.
    </p>
    {#if foundedError}<p class="image-error">{foundedError}</p>{/if}
    {#if foundedDirty}
      <div class="lt-actions tags-actions">
        <button
          class="lt-btn lt-btn-primary lt-btn-sm"
          onclick={() => saveFoundedAt(foundedAt)}
          disabled={savingFounded}
        >{savingFounded ? 'Saving...' : 'Save'}</button>
        <button
          class="lt-btn lt-btn-secondary lt-btn-sm"
          onclick={() => { foundedAt = node?.founded_at || ''; foundedError = ''; }}
          disabled={savingFounded}
        >Cancel</button>
      </div>
    {/if}
  </div>

  <!-- Nonprofit (#448): a fact about how the organisation is set up, said by
       its admins and shown as a badge on the patch's page. -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Nonprofit</span>
    </div>
    <label class="lt-check toggle-row">
      <input
        type="checkbox"
        checked={node?.nonprofit === true}
        disabled={savingNonprofit}
        onchange={(e) => saveNonprofit(e.target.checked)}
      />
      <span>This is a nonprofit organisation</span>
    </label>
    <p class="lt-muted tags-hint" style="margin-top: 0.35rem;">
      Shown as a badge on this patch's page.
    </p>
  </div>

  <!-- AI work (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
       decision 6): said by this patch's admins and shown as a badge on its
       page and cards. An unclaimed patch carries no declaration; whoever
       claims it answers. -->
  {#if node?.status !== 'unclaimed'}
    <div class="links-section">
      <AIWorkQuestion value={node?.ai_work ?? null} disabled={savingAiWork} onchange={saveAiWork} />
    </div>
  {/if}

  <!-- The image and its description save together, unlike every other field
       here. They are only valid as a pair (docs/adr/007), so two separate
       inline edits would force you to write the description first and refuse
       the address until you had — backwards, and unexplained at the point of
       refusal. -->
  <div class="image-section">
    <span class="image-label">Image</span>
    <input class="lt-field" type="url" bind:value={imageUrl} disabled={savingImage} placeholder="https://..." />
    {#if imageUrl.trim()}
      <input class="lt-field" type="text" bind:value={imageAlt} disabled={savingImage} placeholder="Describe the image" />
      <AIUseQuestion bind:value={imageAi} legend="Was AI used to make this image?" disabled={savingImage} />
    {/if}
    <p class="image-hint lt-muted">
      Link a picture you already have online. Patchwork points at it and never
      keeps a copy, so it stays yours.
    </p>
    {#if imageError}<p class="image-error">{imageError}</p>{/if}
    {#if imageDirty}
      <button class="lt-btn lt-btn-sm lt-btn-primary" onclick={saveImage} disabled={savingImage}>
        {savingImage ? 'Saving...' : 'Save image'}
      </button>
    {/if}
  </div>

  <PatchLinksEditor {slug} {node} onChanged={() => patch.value.reload()} />

  <!-- The patch's own link, and the address it ends in, which can change. -->
  <ShareLinkSettings {slug} {node} />

  <!-- The patch's events, for its own website. The framed page answers
       only for a public patch, so a private one is offered nothing. -->
  {#if currentVisibility === 'public'}
    <div class="links-section">
      <div class="links-header">
        <span class="links-label">Events on your website</span>
      </div>
      <EmbedSnippet {slug} {node} />
    </div>
  {/if}

  <!-- Tags section -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Tags</span>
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

  <PatchVisibilityAndPolicy
    {slug}
    {node}
    {currentVisibility}
    {isPatchAdmin}
    onSaveField={saveField}
  />

  <!-- Event suggestions section (docs/adr/026) -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Event suggestions</span>
    </div>
    <label class="lt-check toggle-row">
      <input
        type="checkbox"
        checked={node?.accept_event_suggestions === true}
        disabled={savingSuggestions}
        onchange={(e) => saveSuggestions(e.target.checked)}
      />
      <span>Let non-members suggest events to this patch</span>
    </label>
    <p class="lt-muted tags-hint" style="margin-top: 0.35rem;">
      Suggestions wait in your events queue until an admin approves them.
    </p>
  </div>

  {#if addedBy}
    <div class="links-section">
      <div class="links-header">
        <span class="links-label">Who added this patch</span>
      </div>
      <p class="lt-muted tags-hint">
        {addedBy.display_name || addedBy.username} added this patch to the quilt before it was claimed.
      </p>
      <label class="lt-check toggle-row">
        <input
          type="checkbox"
          checked={patch.value.addedByHidden === true}
          disabled={savingAddedBy}
          onchange={(e) => saveAddedByHidden(e.target.checked)}
        />
        <span>Hide this patch from their profile</span>
      </label>
    </div>
  {/if}

  <!-- We've moved (docs/adr/090). Last, because it is the one setting that
       is about leaving rather than about running the patch. -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">We have moved</span>
    </div>
    <p class="lt-muted tags-hint">
      Point this patch at its new home. The page here keeps working and stays
      readable, with a banner saying where the patch went. New joins, new
      follows and event suggestions from outside are turned away and sent to
      the new address. Members and admins keep everything they had. Clear the
      field to undo it.
    </p>
    <input
      class="lt-field moved-input"
      type="url"
      bind:value={movedTo}
      disabled={savingMoved}
      placeholder="https://their-quilt.example.com/patches/riverside-arts-collective"
    />
    {#if movedError}<p class="image-error">{movedError}</p>{/if}
    {#if movedDirty}
      <div class="lt-actions tags-actions">
        <button
          class="lt-btn lt-btn-primary lt-btn-sm"
          onclick={() => saveMovedTo(movedTo.trim())}
          disabled={savingMoved}
        >{savingMoved ? 'Saving...' : 'Save'}</button>
        <button
          class="lt-btn lt-btn-secondary lt-btn-sm"
          onclick={() => { movedTo = node?.moved_to || ''; movedError = ''; }}
          disabled={savingMoved}
        >Cancel</button>
      </div>
    {/if}
  </div>

</div>

<style>
  .settings-info {
    max-width: var(--pw-measure-narrow);
  }

  .image-section {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.85rem 0;
    border-top: 1px solid var(--color-border);
  }

  .image-label {
    font-size: 0.82rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  .image-hint {
    font-size: 0.78rem;
    line-height: 1.5;
    margin: 0;
  }

  .image-error {
    font-size: 0.8rem;
    color: var(--color-error);
    margin: 0;
  }

  .image-section .lt-btn {
    align-self: flex-start;
  }

  .moved-input {
    width: 100%;
  }

  .ai-section {
    padding: 0 0 0.6rem;
  }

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

  .toggle-row {
    font-size: 0.88rem;
  }

  .toggle-row input {
    accent-color: var(--color-primary);
  }

  .tags-hint {
    font-size: 0.8rem;
    margin-bottom: 0.5rem;
  }

  .tags-actions {
    margin-top: 0.5rem;
  }
</style>
