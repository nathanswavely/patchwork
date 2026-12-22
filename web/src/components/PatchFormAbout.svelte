<script>
  import { isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import { getAiDisclosure } from '../stores/quilt.svelte.js';
  import AIUseQuestion from './AIUseQuestion.svelte';
  import AIWorkQuestion from './AIWorkQuestion.svelte';
  import TagPicker from './TagPicker.svelte';
  import TagReorderLink from './TagReorderLink.svelte';

  // The first step of PatchForm: who the patch is. The fields are the form's
  // own and are bound; the same-named notice is decided there and passed in.
  let {
    mode,
    setupSlug,
    submitting,
    sameNamed,
    name = $bindable(),
    description = $bindable(),
    website = $bindable(),
    tags = $bindable(),
    suggestTags = $bindable(),
    nonprofit = $bindable(),
    aiUse = $bindable(),
    aiWork = $bindable(),
  } = $props();

  let reorderingTags = $state(false);
</script>

{#if mode === 'setup'}
  <div class="field">
    <label class="lt-label" for="setup-slug">Address</label>
    <input class="lt-field" id="setup-slug" type="text" value={setupSlug} disabled readonly />
    <span class="lt-hint field-hint">This is the patch's existing address.</span>
  </div>
{/if}

<div class="field">
  <label class="lt-label" for="name"><span>Name <span class="lt-required">*</span></span></label>
  <input class="lt-field" id="name" type="text" bind:value={name} disabled={submitting} required placeholder="e.g. Riverside Arts Collective" />
  {#if mode === 'create' && sameNamed}
    <!-- Opens in a new tab so the half-filled form survives the look. -->
    <!-- One sentence whether or not the match is the founder's own:
         scope=my includes a patch they only follow, so "you already
         have this" would overclaim. Theirs is still the one linked. -->
    <p class="lt-hint field-hint same-named" role="status">
      {#if sameNamed.status === 'unclaimed'}
        {sameNamed.name} is already listed on this quilt and not yet claimed. If it's yours, claim it rather than adding another.
      {:else}
        There's already a patch called {sameNamed.name} on this quilt.
      {/if}
      <a href="/patches/{sameNamed.slug}" target="_blank" rel="noopener">Open it</a>
    </p>
  {/if}
</div>

<div class="field">
  <label class="lt-label" for="description">Description</label>
  <textarea class="lt-field" id="description" bind:value={description} rows="4" disabled={submitting} placeholder="What is this patch about?"></textarea>
</div>

{#if getAiDisclosure() !== 'off'}
  <div class="field">
    <AIUseQuestion bind:value={aiUse} disabled={submitting} />
  </div>
{/if}

<div class="field">
  <label class="lt-label" for="website">Website</label>
  <input class="lt-field" id="website" type="url" bind:value={website} disabled={submitting} placeholder="https://..." />
</div>

<div class="field">
  <div class="tags-heading">
    <label class="lt-label">Tags</label>
    <TagReorderLink bind:on={reorderingTags} count={tags.length} disabled={submitting} />
  </div>
  <p class="lt-hint field-hint">
    What kind of patch is this? Tags help people find you, and new
    patches are placed near others with the same tags on the quilt.
    The first tag decides your default motif.
    {#if !isInstanceAdmin()}
      Missing a word? Suggest it, and an admin decides whether it
      joins the quilt's tags.
    {/if}
  </p>
  <TagPicker bind:selected={tags} bind:suggested={suggestTags} deferSuggestions bind:reordering={reorderingTags} disabled={submitting} />
</div>

<label class="lt-check">
  <input type="checkbox" bind:checked={nonprofit} disabled={submitting} />
  <span>This is a nonprofit organisation</span>
</label>

<div class="field">
  <AIWorkQuestion bind:value={aiWork} disabled={submitting} />
</div>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex: 1;
  }

  .field-hint {
    margin-bottom: 0.5rem;
  }

  .tags-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  textarea {
    min-height: 80px;
  }
</style>
