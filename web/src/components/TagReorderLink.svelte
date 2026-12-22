<script>
  /**
   * The Reorder link in a Tags heading. It turns the tag picker's reorder
   * mode on and off, and belongs to the heading because the heading is the
   * page's, not the picker's: bind `on` to the picker's `reordering`.
   *
   * Order needs two tags, so the link is absent below that.
   */
  let { on = $bindable(false), count = 0, disabled = false } = $props();
</script>

{#if count > 1}
  <button
    type="button"
    class="lt-btn-link"
    aria-pressed={on}
    onclick={() => { on = !on; }}
    {disabled}
  >{on ? 'Done' : 'Reorder'}</button>
{/if}
