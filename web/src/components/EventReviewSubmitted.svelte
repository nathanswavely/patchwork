<script>
  import { navigate } from '../stores/router.svelte.js';

  let { pendingReviewers, lockSlug } = $props();
</script>

<div class="lt-card pending-confirm">
  <h2>Submitted for review</h2>
  <p class="lt-muted">
    The {pendingReviewers} will look at it. Your event will appear on
    the calendar once it's approved.
  </p>
  <div class="lt-actions field-actions">
    {#if lockSlug}
      <a
        href="/patches/{lockSlug}"
        class="lt-btn lt-btn-primary"
        onclick={(e) => { e.preventDefault(); navigate(`/patches/${lockSlug}`); }}
      >Back to patch</a>
    {:else}
      <a
        href="/events"
        class="lt-btn lt-btn-primary"
        onclick={(e) => { e.preventDefault(); navigate('/events'); }}
      >Back to events</a>
    {/if}
  </div>
</div>

<style>
  .pending-confirm h2 {
    font-size: 1.1rem;
    margin-bottom: 0.35rem;
  }

  .field-actions {
    padding-top: 0.5rem;
  }
</style>
