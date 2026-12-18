<script>
  /**
   * One section of the patch profile (docs/adr/042): a glimpse of a room
   * whose heading is the door into it, with at most one thing beside the
   * heading, an act or what is waiting there. PatchProfileGlimpses draws
   * its own sections with these same rules; the rooms added since are
   * components of their own and share this frame.
   */
  import { navigate } from '../stores/router.svelte.js';

  let {
    title = '',
    href = '',
    // Beside the heading: { label, href, waiting }. `waiting` marks a count
    // of something that needs the viewer, where a plain one is an act.
    action = null,
    children,
  } = $props();

  function go(path) {
    return (e) => { e.preventDefault(); navigate(path); };
  }
</script>

<section class="profile-section">
  <div class="section-head">
    <a class="section-title" {href} onclick={go(href)}>{title}</a>
    {#if action}
      <a class="section-action" class:waiting={action.waiting} href={action.href} onclick={go(action.href)}>{action.label}</a>
    {/if}
  </div>
  {@render children?.()}
</section>

<style>
  .profile-section {
    border-top: 1px solid var(--color-border);
    padding: 1.25rem 0;
  }

  .section-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.75rem;
    margin-bottom: 0.75rem;
  }

  .section-title {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--color-text-muted);
    text-decoration: none;
  }

  a.section-title:hover {
    color: var(--color-text);
    text-decoration: underline;
  }

  .section-action {
    font-size: 0.78rem;
    font-weight: 500;
    color: var(--color-primary);
    text-decoration: none;
    flex-shrink: 0;
  }

  .section-action.waiting {
    color: var(--color-error);
    font-weight: 600;
  }

  .section-action:hover {
    text-decoration: underline;
  }
</style>
