<script>
  import { X } from 'phosphor-svelte';
  import WorkspaceSearch from './WorkspaceSearch.svelte';

  let {
    fixed, loadingPatch, hostingPatch, error, submitting, willReview, reviewers,
    trustAsk, clearPatch, hostingPatchProvider, choosePatch,
  } = $props();
</script>

<div class="field">
  <label class="lt-label" for="node"><span>Hosting Patch <span class="lt-required">*</span></span></label>
  {#if fixed}
    <!-- Stated, not asked. An edit cannot move an event between
         patches and a suggestion goes to the patch you came from,
         so a control here would be a dropdown that refuses to open. -->
    {#if loadingPatch}
      <p class="fixed-patch lt-muted">Loading…</p>
    {:else if hostingPatch}
      <p class="fixed-patch">{hostingPatch.name}</p>
    {:else}
      <p class="lt-muted" style="font-size: 0.85rem;">
        {error || 'Could not load this patch.'}
      </p>
    {/if}
  {:else if hostingPatch}
    <span class="chosen-patch">
      {hostingPatch.name}
      <button
        type="button"
        class="chip-x"
        title="Choose a different patch"
        disabled={submitting}
        onclick={clearPatch}
      >
        <X size={11} />
      </button>
    </span>
  {:else}
    <WorkspaceSearch
      variant="picker"
      matchField
      browse
      inputId="node"
      placeholder="Find a patch…"
      provider={hostingPatchProvider}
      onSelect={choosePatch}
    />
  {/if}
  {#if !fixed && willReview}
    <p class="lt-hint image-hint">
      You aren't a member of this patch, so the {reviewers} will look
      at your event before it appears.
    </p>
    {@render trustAsk()}
  {/if}
</div>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex: 1;
  }

  .image-hint {
    margin: 0.3rem 0 0;
  }

  .fixed-patch {
    margin: 0;
    padding: 0.1rem 0;
    font-weight: 500;
  }

  .chosen-patch {
    display: inline-flex;
    align-items: center;
    align-self: flex-start;
    gap: 0.3rem;
    padding: 0.15rem 0.55rem;
    border: 1px dashed var(--color-border);
    border-radius: 999px;
    background: var(--color-surface);
    font-size: 0.85rem;
    font-weight: 600;
  }

  .chip-x {
    display: inline-flex;
    align-items: center;
    padding: 0;
    border: none;
    background: none;
    color: var(--color-text-muted);
    cursor: pointer;
  }

  .chip-x:hover:not(:disabled) {
    color: var(--color-text);
  }
  /* The only way to change the hosting patch; on a finger it is a real
     target, reaching into the chip's padding rather than growing it. */
  @media (pointer: coarse) {
    .chip-x {
      min-width: 36px;
      min-height: 36px;
      justify-content: center;
      margin: -0.5rem -0.6rem -0.5rem -0.3rem;
    }
  }
</style>
