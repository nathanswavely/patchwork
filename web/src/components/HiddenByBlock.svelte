<script>
  /**
   * The one line that stands where a blocked person's notice, reply or
   * comment would be (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md,
   * decisions 2 and 3). There is no control to show the item: the server sent
   * no text, and the way back is Unblock on the person's profile.
   */
  import { navigate } from '../stores/router.svelte.js';

  let { username = '', name = '' } = $props();
  let label = $derived(name || username);
</script>

<p class="hidden-by-block lt-muted">
  Hidden. You blocked
  {#if username}
    <a href="/users/{username}" onclick={(e) => { e.preventDefault(); navigate(`/users/${username}`); }}>{label}</a>.
  {:else}
    {label}.
  {/if}
</p>

<style>
  .hidden-by-block {
    margin: 0;
    font-size: 0.85rem;
  }
</style>
