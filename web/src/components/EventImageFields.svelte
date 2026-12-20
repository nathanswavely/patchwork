<script>
  import AIUseQuestion from './AIUseQuestion.svelte';

  let { imageUrl = $bindable(), imageAlt = $bindable(), imageAi = $bindable(), askAi, submitting } = $props();
</script>

<div class="field">
  <label class="lt-label" for="image-url">Image address</label>
  <input class="lt-field" id="image-url" type="url" bind:value={imageUrl} disabled={submitting} placeholder="https://..." />
  <p class="lt-hint image-hint">
    Link a flyer or photo you already have online. Patchwork points at
    it and never keeps a copy.
  </p>
</div>

<!-- The description only appears once there is something to describe.
     Asking for alt text beside an empty address is a field with no
     referent. -->
{#if imageUrl.trim()}
  <div class="field">
    <label class="lt-label" for="image-alt">Describe the image</label>
    <input class="lt-field" id="image-alt" type="text" bind:value={imageAlt} disabled={submitting} placeholder="Flyer for the March show" />
    <p class="lt-hint image-hint">
      Read aloud by screen readers, and shown if the image stops
      loading.
    </p>
  </div>
  {#if askAi}
    <div class="field">
      <AIUseQuestion bind:value={imageAi} legend="Was AI used to make this image?" disabled={submitting} />
    </div>
  {/if}
{/if}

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
</style>
