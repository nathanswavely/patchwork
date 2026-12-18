<script>
  // "Lend a hand", the door on a patch's page beside Join
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 4). Two doors, because a coordinator answers this one and the
  // patch's admins answer Join.
  //
  // The patch head draws it while the node payload says `takes_volunteers`
  // and the viewer is not already a member or admin, who have the tab. A
  // signed-out person is sent to sign in and brought back to the page.
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { HandHeart } from 'phosphor-svelte';

  let { slug = '', size = 'md' } = $props();

  let href = $derived(`/patches/${slug}/lend-a-hand`);

  function go(e) {
    e.preventDefault();
    navigate(isLoggedIn() ? href : `/login?redirect=${encodeURIComponent(href)}`);
  }
</script>

<a {href} class="lt-btn lt-btn-secondary lend-a-hand" class:lt-btn-sm={size === 'sm'} onclick={go}>
  <HandHeart size={16} weight="duotone" /> Lend a hand
</a>

<style>
  .lend-a-hand {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
</style>
