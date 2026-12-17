<script>
  /**
   * One tile, drawn the way the quilt draws it: a curated block by its key,
   * or a drafted block (docs/adr/029), in a palette, at a rotation. Every
   * picker that shows a tile draws it here, so a preview cannot disagree
   * with another preview of the same choice.
   *
   * palette: { primary, secondary, bg, slots? }. A drafted block colors its
   * pieces from `slots` (the bundle), a curated one from the first three.
   */
  import * as d3 from 'd3';
  import { BLOCKS, renderDraftBlock } from '../lib/quiltBlocks.js';

  let { block, palette, rotation = 0, size = 84, label = 'Tile preview', logo = null } = $props();

  let el = $state(null);

  $effect(() => {
    if (!el) return;
    // Read deeply, so sewing a seam or swapping a fabric redraws.
    const b = block && typeof block === 'object' ? JSON.parse(JSON.stringify(block)) : block;
    const p = JSON.parse(JSON.stringify(palette));
    const svg = d3.select(el);
    svg.selectAll('*').remove();
    const g = svg.append('g');
    if (rotation) g.attr('transform', `rotate(${rotation}, ${size / 2}, ${size / 2})`);
    if (b && typeof b === 'object') {
      renderDraftBlock(g, size, b, p, logo, rotation);
      return;
    }
    const curated = BLOCKS.find((x) => x.key === b) || BLOCKS[0];
    curated.render(g, size, { primary: p.primary, secondary: p.secondary, bg: p.bg });
  });
</script>

<svg
  bind:this={el}
  class="tile-preview"
  viewBox="0 0 {size} {size}"
  width={size}
  height={size}
  role="img"
  aria-label={label}
></svg>

<style>
  .tile-preview {
    display: block;
  }
</style>
