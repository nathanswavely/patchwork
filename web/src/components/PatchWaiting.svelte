<script>
  /**
   * What is waiting on the viewer in this patch, as one line at the head of
   * the profile's glimpses: each part a link to the room where it is
   * answered. It repeats what the headings below it say, so that somebody
   * with something to answer does not have to scroll to learn of it.
   *
   * Drawn only when something waits, and only from numbers the rooms
   * themselves reported for this viewer, so a visitor never sees it.
   */
  import { navigate } from '../stores/router.svelte.js';

  let { slug = '', helpRequests = 0, helpAsks = 0, joinAsks = 0, votesOwed = 0 } = $props();

  let parts = $derived([
    helpRequests > 0 ? { label: `${helpRequests} asking for a hand`, href: `/patches/${slug}/lend-a-hand/requests` } : null,
    helpAsks > 0 ? { label: `${helpAsks} asking to volunteer`, href: `/patches/${slug}/lend-a-hand/volunteers` } : null,
    joinAsks > 0 ? { label: `${joinAsks} asking to join`, href: `/patches/${slug}/members` } : null,
    votesOwed > 0 ? { label: `${votesOwed} to vote on`, href: `/patches/${slug}/governance/proposals` } : null,
  ].filter(Boolean));
</script>

{#if parts.length > 0}
  <p class="waiting">
    {#each parts as part, i (part.href)}
      {#if i > 0}{' · '}{/if}<a href={part.href} onclick={(e) => { e.preventDefault(); navigate(part.href); }}>{part.label}</a>
    {/each}
  </p>
{/if}

<style>
  .waiting {
    margin: 0 0 1rem;
    text-align: center;
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }

  .waiting a {
    color: var(--color-error);
    font-weight: 600;
    text-decoration: none;
  }

  .waiting a:hover { text-decoration: underline; }
</style>
