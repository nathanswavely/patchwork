<script>
  /**
   * What the signup pages add for somebody who came to make a patch
   * (lib/creatorFlow.js): the patch's name, asked first and under its own
   * heading, and then a heading that says the fields after it are about the
   * person. Two names are asked for on one screen, and people have typed
   * the group's into their own username, which cannot be changed. So the
   * patch comes first, where they expect it, and the account is introduced
   * as something else.
   *
   * Placed at the top of the form on both account pages (the emailed link's
   * completion page and the invite page). The name is optional and nothing
   * is made from it here: it is handed to the creation form, which opens
   * with it filled in.
   */
  let { value = $bindable(''), disabled = false } = $props();
</script>

<h2 class="part">Your patch</h2>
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

<h2 class="part part-you">You</h2>
<p class="part-note lt-muted">Your own account, separate from the patch. Use your own name below, not the group's.</p>

<style>
  .part {
    font-size: 1rem;
    font-weight: 600;
    margin: 0;
  }

  .part-you {
    margin-top: 1.25rem;
    padding-top: 1.25rem;
    border-top: 1px solid var(--color-border);
  }

  .part-note {
    font-size: 0.85rem;
    line-height: 1.5;
    margin: -0.4rem 0 0;
  }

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
