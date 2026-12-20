<script>
  /**
   * A patch's whole design, opened from its profile's head: the block,
   * fabrics and rotation the quilt draws, as one square at a size a reader
   * can study. The cover behind the name runs the same block as a band and
   * the scrim and the name sit over most of it; the quilt shows it whole
   * but only as large as the patch's tile happens to be.
   *
   * It names the block where the block has a name. A block nobody chose is
   * still drawn from the same list, so its name is as true as a chosen
   * one's.
   */
  import Modal from './Modal.svelte';
  import PatchTile from './PatchTile.svelte';
  import { navigate } from '../stores/router.svelte.js';
  import { BLOCKS, getBlockIndex } from '../lib/quiltBlocks.js';
  import { isValidDraft } from '../lib/draftGeometry.js';

  let { open = false, onClose = () => {}, node = null, slug = '', isAdmin = false } = $props();

  let drafted = $derived.by(() => {
    const block = node?.appearance?.block;
    return !!block && typeof block === 'object' && isValidDraft(block);
  });
  let blockName = $derived(
    !node ? '' : drafted ? 'Drafted block' : BLOCKS[getBlockIndex(node.id, node.appearance)]?.name || '',
  );

  let appearanceHref = $derived(`/patches/${slug}/settings/appearance`);
</script>

<Modal {open} label="Design of {node?.name || 'this patch'}" {onClose}>
  {#snippet children()}
    <div class="patch-design">
      <h2 class="design-title">{node?.name}</h2>
      <div class="design-tile">
        <PatchTile patch={node} size={360} />
      </div>
      {#if blockName}
        <p class="design-block lt-muted">{blockName}</p>
      {/if}
      {#if isAdmin && slug}
        <p class="design-edit">
          <a
            href={appearanceHref}
            onclick={(e) => { e.preventDefault(); onClose(); navigate(appearanceHref); }}
          >Change appearance</a>
        </p>
      {/if}
    </div>
  {/snippet}
</Modal>

<style>
  /* Stated here: the head this opens from centres its text in one layout
     and sets it left in another, and a modal declared there inherits
     whichever it was. */
  .patch-design {
    text-align: center;
  }

  .design-title {
    font-size: 1.15rem;
    font-weight: 700;
    margin-bottom: 0.75rem;
    padding: 0 1.5rem;
    overflow-wrap: anywhere;
  }

  /* Square, as wide as the dialog allows and never taller than the screen
     can show with the name above it and the block's name below. */
  .design-tile {
    position: relative;
    width: min(100%, 62vh);
    aspect-ratio: 1;
    margin: 0 auto;
    border-radius: var(--radius);
    overflow: hidden;
  }

  .design-block {
    font-size: 0.88rem;
    margin: 0.6rem 0 0;
  }

  .design-edit {
    font-size: 0.88rem;
    margin: 0.35rem 0 0;
  }
</style>
