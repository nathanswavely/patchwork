<script>
  // "Ask for a hand", the door on a patch's page for its own members
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
  // The patch head draws it while the node payload says `takes_requests`
  // and the viewer is a member or admin, the people who may ask.
  import { navigate } from '../stores/router.svelte.js';
  import { HandWaving } from 'phosphor-svelte';

  let { slug = '', size = 'md' } = $props();

  let href = $derived(`/patches/${slug}/ask-for-a-hand`);
</script>

<a {href} class="lt-btn lt-btn-secondary ask-for-a-hand" class:lt-btn-sm={size === 'sm'} onclick={(e) => { e.preventDefault(); navigate(href); }}>
  <HandWaving size={16} weight="duotone" /> Ask for a hand
</a>

<style>
  .ask-for-a-hand {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
</style>
