<script>
  /**
   * The round funnel button with its count badge: the one filter button the
   * chip row (FilterChips) and the Events page (FilterFunnel) share.
   *
   * `hides` is the chip row's shown state, where the same spot hides the
   * row again: the funnel becomes an eye shut, never an X, which would read
   * as clearing the filter it leaves standing.
   */
  import { EyeSlash, FunnelSimple } from 'phosphor-svelte';

  let {
    label,
    count = 0,
    on = false,
    hides = false,
    glass = false,
    expanded = false,
    onclick,
    width = $bindable(0),
  } = $props();
</script>

<button
  class="chips-toggle"
  class:on
  class:glass
  {onclick}
  title={label}
  aria-label="{label}{count > 0 && !hides ? `, ${count} active` : ''}"
  aria-expanded={expanded}
  bind:offsetWidth={width}
>
  {#if hides}
    <EyeSlash size={14} weight="bold" />
  {:else}
    <FunnelSimple size={14} weight="bold" />
    {#if count > 0}<span class="lt-count lt-count-corner lt-tone-primary chips-badge">{count}</span>{/if}
  {/if}
</button>

<style>
  /* One size whether it stands alone or leads the chip row, so showing and
     hiding the chips never moves it. On desktop that size is the canvas
     controls' height, so the row keeps its line; a phone keeps the larger
     target. */
  .chips-toggle {
    position: relative;
    flex-shrink: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    width: var(--pw-canvas-control-h);
    height: var(--pw-canvas-control-h);
    padding: 0;
    /* Matches the mobile filter FAB: text-muted-derived border so the
       circle keeps a visible edge in the dark theme too. */
    border: 1px solid color-mix(in srgb, var(--color-text-muted) 45%, transparent);
    border-radius: 999px;
    background: var(--color-surface);
    color: var(--color-text-muted);
    cursor: pointer;
    transition: border-color 150ms ease, color 150ms ease;
  }

  @media (max-width: 768px) {
    .chips-toggle {
      width: 36px;
      height: 36px;
    }
  }

  .chips-toggle:hover {
    border-color: var(--color-primary);
    color: var(--color-text);
  }

  /* Reads as switched on: the state the next press will undo. */
  .chips-toggle.on {
    border-color: color-mix(in srgb, var(--color-text) 55%, transparent);
    color: var(--color-text);
  }

  .chips-badge {
    top: -5px;
    right: -7px;
  }

  /* On a canvas the button floats, so it carries its own glass backdrop. */
  .chips-toggle.glass {
    background: var(--color-glass);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    box-shadow: 0 2px 12px var(--color-shadow);
  }

  @media (prefers-reduced-motion: reduce) {
    .chips-toggle {
      transition: none;
    }
  }
</style>
