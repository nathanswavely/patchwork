<script>
  /**
   * The one question about the patch asked at signup, of somebody who came
   * to make one: its name. Used by both account doors (the emailed link's
   * completion page and the invite page) and handed to the creation form,
   * which opens with it filled in. Optional, and nothing is made from it
   * here: the patch is still created by the form's one request.
   */
  let { value = $bindable(''), disabled = false } = $props();
</script>

<label for="creator-patch-name">Your patch's name</label>
<input
  class="lt-field"
  id="creator-patch-name"
  type="text"
  bind:value
  placeholder="e.g. Gallery Row, Lancaster Beats Lab"
  maxlength="120"
  {disabled}
/>
<p class="hint lt-muted">The band, venue or group you're adding. You can change it on the next screen.</p>

<style>
  label {
    font-size: 0.85rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  .hint {
    font-size: 0.78rem;
    margin: -0.4rem 0 0;
  }
</style>
