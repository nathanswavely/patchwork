<script>
  import { api } from '../lib/api.js';
  import { navigate, getQuery } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { isTrustedContributor } from '../stores/auth.svelte.js';
  import TagPicker from '../components/TagPicker.svelte';
  import AIUseQuestion from '../components/AIUseQuestion.svelte';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import { getAiDisclosure } from '../stores/quilt.svelte.js';

  // Arriving from a search that found nothing: the query becomes the name so
  // nobody retypes what they just typed. Editable like any other field.
  let name = $state(getQuery().get('name') || '');
  let description = $state('');
  let website = $state('');
  let links = $state([{ url: '', label: '' }]);
  let address = $state('');
  // The calendar a suggestion carries (docs/adr/2026-09-18-trust-has-a-
  // scope-and-a-suggestion-carries-its-calendar): checked through the same
  // detection event sources already use, so a URL Patchwork cannot read is
  // refused now rather than never.
  let feedUrl = $state('');
  // Tags are optional on a community suggestion — an admin can add them at
  // review time if the submitter skips this (docs/adr/021).
  let tags = $state([]);
  // A word the list lacks, in the suggester's own words, for the admin who
  // reviews the listing (docs/adr/2026-12-09-a-suggestion-can-name-a-word-
  // the-list-lacks.md). A note, never a tag: the picker above still takes
  // only words the quilt has.
  let missingTags = $state('');
  // Whether the place is a nonprofit, as far as the suggester knows (#448).
  // The reviewer sees it and can correct it; the owner can change it later.
  let nonprofit = $state(false);
  // Whether AI wrote the description: the suggester answers for what they
  // typed (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). There is
  // no patch-level declaration here, since an unclaimed patch carries none.
  let aiUse = $state(null);
  // The account's "show my name on patches I add" switch (docs/adr/2026-12-05-
  // credit-is-for-adding-never-for-owning.md). One switch for everything the
  // person adds, so changing it here changes it everywhere; it is only
  // written when it differs from what is stored.
  let creditAdded = $state(false);
  let creditStored = $state(false);
  let submitting = $state(false);
  let error = $state('');

  // Quilt-wide trusted contributors waive listing review too (decision 4):
  // their suggestion lands as an unclaimed patch at once. Everyone else
  // waits on an instance admin.
  let trustedQuiltWide = $derived(isTrustedContributor());

  function addLink() {
    links = [...links, { url: '', label: '' }];
  }

  function removeLink(i) {
    links = links.filter((_, idx) => idx !== i);
  }

  $effect(() => {
    api('auth/me')
      .then((me) => {
        creditStored = !!me.credit_added_patches;
        creditAdded = creditStored;
      })
      .catch(() => {});
  });

  async function handleSubmit() {
    if (!name.trim()) { error = 'Name is required'; return; }
    const aiMissing = aiAnswerMissing(getAiDisclosure(), aiUse);
    if (aiMissing) { error = aiMissing; return; }
    submitting = true;
    error = '';
    try {
      const cleanLinks = links.filter(l => l.url.trim()).map(l => ({
        url: l.url.trim(),
        label: l.label.trim() || undefined,
      }));
      if (creditAdded !== creditStored) {
        await api('auth/me', { method: 'PATCH', body: { credit_added_patches: creditAdded } });
        creditStored = creditAdded;
      }
      const body = {
        name: name.trim(),
        description: description.trim(),
        website: website.trim() || undefined,
        links: cleanLinks.length > 0 ? cleanLinks : undefined,
        address: address.trim() || undefined,
        feed_url: feedUrl.trim() || undefined,
        tags: tags.length > 0 ? tags : undefined,
        missing_tags: !trustedQuiltWide && missingTags.trim() ? missingTags.trim() : undefined,
        nonprofit: nonprofit || undefined,
        ai_use: aiField(getAiDisclosure(), aiUse),
      };
      const result = await api('submissions', { method: 'POST', body });
      if (result.node) {
        showToast('Patch added to the quilt!', 'success');
        navigate(`/patches/${result.node.slug}`);
      } else {
        showToast("Suggested. An admin will review it and you'll be notified.", 'success');
        navigate('/');
      }
    } catch (e) {
      if (e.status === 409) {
        error = 'A patch with a similar name already exists.';
      } else {
        error = e.message || 'Something went wrong.';
      }
    } finally {
      submitting = false;
    }
  }
</script>

<div class="submit-page lt-fade-in">
  <h1>Suggest a patch</h1>
  <p class="lt-muted">Know a place or group that should be on the map? Suggest it here and the real owner can claim it later.</p>

  <form onsubmit={(e) => { e.preventDefault(); handleSubmit(); }}>
    <div class="field">
      <label class="lt-label" for="name"><span>Name <span class="lt-required">*</span></span></label>
      <input class="lt-field" id="name" type="text" bind:value={name} placeholder="e.g. Riverside Arts Collective" disabled={submitting} />
    </div>

    <div class="field">
      <label class="lt-label" for="description">Description</label>
      <textarea class="lt-field" id="description" bind:value={description} rows="3" placeholder="What is this place/group about?" disabled={submitting}></textarea>
    </div>

    {#if getAiDisclosure() !== 'off'}
      <div class="field">
        <AIUseQuestion bind:value={aiUse} disabled={submitting} />
      </div>
    {/if}

    <div class="field">
      <label class="lt-label" for="website">Website</label>
      <input class="lt-field" id="website" type="url" bind:value={website} placeholder="https://..." disabled={submitting} />
    </div>

    <div class="field">
      <label class="lt-label" for="feed-url"><span>Events feed <span class="lt-optional">(optional)</span></span></label>
      <input class="lt-field" id="feed-url" type="url" bind:value={feedUrl} placeholder="https://..." disabled={submitting} />
      <span class="lt-hint field-hint">An ICS link or an events page. An RSS feed works if its site has a calendar.</span>
    </div>

    <div class="field">
      <label class="lt-label">Links</label>
      {#each links as link, i}
        <div class="link-row">
          <input class="lt-field" type="url" bind:value={link.url} placeholder="https://..." disabled={submitting} />
          <input class="lt-field" type="text" bind:value={link.label} placeholder="Label (optional)" disabled={submitting} />
          {#if links.length > 1}
            <button type="button" class="remove-btn" onclick={() => removeLink(i)} disabled={submitting}>&times;</button>
          {/if}
        </div>
      {/each}
      <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={addLink} disabled={submitting}>+ Add link</button>
    </div>

    <div class="field">
      <label class="lt-label" for="address"><span>Address <span class="lt-optional">(optional)</span></span></label>
      <input class="lt-field" id="address" type="text" bind:value={address} placeholder="123 Main St, Your Town" disabled={submitting} />
    </div>

    <div class="field">
      <label class="lt-label"><span>Tags <span class="lt-optional">(optional)</span></span></label>
      <TagPicker bind:selected={tags} disabled={submitting} />
    </div>

    {#if !trustedQuiltWide}
      <div class="field">
        <label class="lt-label" for="missing-tags"><span>A tag you couldn't find <span class="lt-optional">(optional)</span></span></label>
        <input class="lt-field" id="missing-tags" type="text" maxlength="200" bind:value={missingTags} placeholder="e.g. risograph" disabled={submitting} />
        <span class="lt-hint field-hint">The admin who reviews this will see it and decide whether to add it.</span>
      </div>
    {/if}

    <label class="lt-check">
      <input type="checkbox" bind:checked={nonprofit} disabled={submitting} />
      <span>This is a nonprofit organisation</span>
    </label>

    <label class="lt-check">
      <input type="checkbox" bind:checked={creditAdded} disabled={submitting} />
      <span>Show my name as the person who added this</span>
    </label>
    <span class="lt-hint field-hint">This applies to everything you add. You can change it any time in Account settings.</span>

    {#if error}
      <p class="lt-error-text">{error}</p>
    {/if}

    <p class="lt-muted review-note">
      {#if trustedQuiltWide}
        As a trusted contributor, your suggestion joins the quilt at once.
      {:else}
        An instance admin reviews suggestions. Once it's approved, you can add its events without review until its owner claims it.
      {/if}
    </p>

    <div class="lt-actions form-actions">
      <button type="submit" class="lt-btn lt-btn-primary" disabled={submitting}>
        {submitting ? 'Submitting...' : 'Submit'}
      </button>
      <button type="button" class="lt-btn lt-btn-secondary" onclick={() => navigate('/')} disabled={submitting}>Cancel</button>
    </div>
  </form>
</div>

<style>
  .submit-page {
    max-width: var(--pw-measure-narrow);
  }

  h1 {
    font-size: 1.4rem;
    margin-bottom: 0.25rem;
  }

  h1 + .lt-muted {
    margin-bottom: 1.5rem;
    font-size: 0.88rem;
  }

  form {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }

  .review-note {
    font-size: 0.85rem;
  }

  .link-row {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    margin-bottom: 0.35rem;
  }

  .link-row input:first-child {
    flex: 2;
  }

  .link-row input:nth-child(2) {
    flex: 1;
  }

  .remove-btn {
    border: none;
    background: none;
    color: var(--color-text-muted);
    font-size: 1.2rem;
    cursor: pointer;
    padding: 0 0.25rem;
  }

  .remove-btn:hover {
    color: var(--color-error);
  }

  .form-actions {
    padding-top: 0.5rem;
  }
</style>
