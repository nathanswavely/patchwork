<script>
  /**
   * A patch's logo on a plate
   * (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md): the logo once, whole
   * and in its own colours, on white so it reads over any fabric. Drawn only
   * for a logo the reader was handed, which for anyone outside the patch's
   * admins means an approved one.
   */
  let { logo = null, name = '', size = 56 } = $props();
</script>

{#if logo?.url}
  <span class="patch-logo" style="--logo-size: {size}px">
    <img src={logo.url} alt="{name} logo" width={size} height={size} decoding="async" />
  </span>
{/if}

<style>
  .patch-logo {
    display: block;
    width: var(--logo-size);
    height: var(--logo-size);
    padding: calc(var(--logo-size) * 0.07);
    box-sizing: border-box;
    background: #fff;
    border-radius: calc(var(--logo-size) * 0.18);
    box-shadow: 0 1px 4px rgba(0, 0, 0, 0.35);
  }

  .patch-logo img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
</style>
