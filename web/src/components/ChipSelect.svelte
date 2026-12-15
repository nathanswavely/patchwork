<script>
  // A select that sits in a row of chips and is the same size as them.
  //
  // With a mouse it is the select itself, styled as a chip. On a touch
  // screen a select's text is held at 16px (app.css), because iOS zooms the
  // page when a smaller field takes focus, and that made it a third taller
  // than the chip beside it. So there the chip is drawn as text and the
  // select lies over it, invisible and still 16px: a tap opens the system's
  // own picker and nothing zooms.
  //
  // Size comes from --chip-pad-y, --chip-pad-x and --chip-font, which the
  // row sets once for every chip in it.
  import { CaretDown } from 'phosphor-svelte';

  let { value, onchange, label, minWidth = null, children } = $props();

  let el = $state(null);
  let shown = $state('');

  // The words of the chosen option, read from the option itself so they are
  // written once, where the caller wrote them.
  $effect(() => {
    void value;
    shown = el?.selectedOptions[0]?.textContent ?? '';
  });
</script>

<label class="chip-select" style:--chip-min={minWidth}>
  <span class="face" aria-hidden="true">
    {shown}
    <CaretDown size={12} weight="bold" />
  </span>
  <select
    bind:this={el}
    aria-label={label}
    {value}
    onchange={(e) => onchange(e.currentTarget.value)}
  >
    {@render children()}
  </select>
</label>

<style>
  .chip-select {
    position: relative;
    display: inline-flex;
  }

  .face {
    display: none;
  }

  select,
  .face {
    align-items: center;
    gap: 5px;
    border: 1px solid var(--color-border);
    border-radius: 999px;
    background-color: transparent;
    font-family: inherit;
    font-size: var(--chip-font, 0.75rem);
    font-weight: 600;
    color: var(--color-text-muted);
    white-space: nowrap;
    cursor: pointer;
    transition: color 150ms ease, border-color 150ms ease;
  }

  /* The select takes its padding through Liquid Textile's tokens, which
     also place its chevron; padding here would put the text under it.
     Chromium's styled select is as wide as the choice showing, so a caller
     whose chip would otherwise change width between choices, and move its
     neighbours each time, gives it a floor. */
  select {
    --lt-field-pad-y: var(--chip-pad-y, 4px);
    --lt-field-pad-x: var(--chip-pad-x, 10px);
    min-width: var(--chip-min, 0);
  }

  .chip-select:hover select,
  .chip-select:hover .face {
    color: var(--color-text);
    border-color: var(--color-primary);
  }

  /* Where the browser draws the option list itself, it does not inherit
     this control's transparent background: the popup lands on the UA's own
     surface while the options keep our muted text, which in dark mode is
     pale-on-pale. Where Liquid Textile draws the list (base-select, fine
     pointer), it sets these already, and this rule would paint over its
     hover rows. */
  @supports not (appearance: base-select) {
    select :global(option) {
      background: var(--color-surface);
      color: var(--color-text);
    }
  }

  @media (pointer: coarse) {
    .face {
      display: inline-flex;
      padding: var(--chip-pad-y, 4px) var(--chip-pad-x, 10px);
    }

    select {
      position: absolute;
      inset: 0;
      width: 100%;
      height: 100%;
      min-height: 0;
      min-width: 0;
      opacity: 0;
    }

    .chip-select:focus-within .face {
      outline: 2px solid var(--color-primary);
      outline-offset: 2px;
    }

    select :global(option) {
      background: var(--color-surface);
      color: var(--color-text);
    }
  }
</style>
