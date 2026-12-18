<script>
  /**
   * A row inside a glimpse (GlimpseSection): a title and one quiet line
   * under it, the whole row a link to the thing itself.
   */
  import { navigate } from '../stores/router.svelte.js';

  let { href = '', title = '', detail = '' } = $props();
</script>

<a class="row" {href} onclick={(e) => { e.preventDefault(); navigate(href); }}>
  <span class="title">{title}</span>
  {#if detail}<span class="detail lt-muted">{detail}</span>{/if}
</a>

<style>
  .row {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    padding: 0.5rem;
    text-decoration: none;
    color: var(--color-text);
    border-radius: var(--radius);
    transition: background 100ms ease;
  }

  .row:hover {
    background: var(--color-overlay);
    text-decoration: none;
  }

  .title {
    font-size: 0.88rem;
    font-weight: 500;
    overflow-wrap: anywhere;
  }

  .detail {
    font-size: 0.8rem;
    overflow-wrap: anywhere;
  }
</style>
