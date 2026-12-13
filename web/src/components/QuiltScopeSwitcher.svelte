<script>
  /**
   * The quilt switcher in the global bar's leading slot: the quilt's name
   * and mark, and the menu that moves between this quilt, My Quilt and the
   * doorways to other quilts (docs/adr/024, docs/adr/035).
   */
  import { navigate } from '../stores/router.svelte.js';
  import { scopedPath, surfaceForRoute } from '../lib/scope.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { getInstanceName, getInstanceIconUrl, getNeighborQuilts } from '../stores/quilt.svelte.js';
  import { switcherQuilts, fetchQuiltInfo } from '../stores/multiQuilt.svelte.js';
  import { ltMenu } from '../lib/lt.js';
  import { ArrowSquareOut, CaretDown, House } from 'phosphor-svelte';

  let { quiltScope = 'local', routeName = 'home' } = $props();

  let scopeMenuEl = $state(null);

  let activeScopeLabel = $derived(quiltScope === 'my' ? 'My Quilt' : getInstanceName());

  // On a narrow bar the name shrinks to the room it has. The fade at its
  // right edge goes on only when the name is actually cut off, so a short
  // name keeps its last letters, and the title carries the whole name then.
  let logoLabelEl = $state(null);
  let logoLabelClipped = $state(false);
  $effect(() => {
    activeScopeLabel;
    const el = logoLabelEl;
    if (!el) return;
    const measure = () => { logoLabelClipped = el.scrollWidth - el.clientWidth > 1; };
    measure();
    document.fonts?.ready.then(measure);
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  });

  // The quilt switcher's other-quilt entries: neighbors (instance-curated,
  // visible to everyone) + personal connected quilts + registry overlay.
  // Every one is a doorway — objects blend, places don't (docs/adr/024):
  // another quilt is visited at its own address, never rendered here.
  let otherQuilts = $derived(switcherQuilts(getNeighborQuilts(), window.location.origin));

  // Display names fetched lazily, the first time the menu is reached for.
  let quiltDetails = $state({});
  function loadQuiltDetails() {
    for (const q of otherQuilts) {
      if (quiltDetails[q.url] !== undefined) continue;
      quiltDetails[q.url] = null; // pending
      fetchQuiltInfo(q.url).then((info) => {
        quiltDetails = {
          ...quiltDetails,
          [q.url]: { name: info?.name || q.name || q.url.replace(/^https?:\/\//, '') },
        };
      });
    }
  }

  function selectQuilt(q) {
    window.open(q.url, '_blank', 'noopener');
  }

  // Flipping scope keeps the surface you're on and just swaps the scope
  // segment (docs/adr/035): from /map to /map/my, from /events/my to
  // /events. On a page with no scope-able surface (a patch profile), land
  // on the scope root. Scope reads as "same view, other quilt", not "go
  // home".
  function selectScope(scope) {
    navigate(scopedPath(surfaceForRoute(routeName) || 'quilt', scope));
  }
</script>

<div class="scope-switcher">
  <button
    class="scope-btn"
    use:ltMenu={{ list: scopeMenuEl }}
    onclick={loadQuiltDetails}
    onkeydown={loadQuiltDetails}
  >
    {#if quiltScope === 'my'}
      <House class="logo-icon" size={20} weight="duotone" />
    {:else if getInstanceIconUrl()}
      <img class="logo-icon quilt-icon-img" src={getInstanceIconUrl()} alt="" width="20" height="20" />
    {:else}
      <svg class="logo-icon" width="20" height="20" viewBox="0 0 24 24" fill="none">
        <rect x="2" y="2" width="9" height="9" rx="1" stroke="currentColor" stroke-width="2"/>
        <rect x="13" y="2" width="9" height="9" rx="1" stroke="currentColor" stroke-width="2"/>
        <rect x="2" y="13" width="9" height="9" rx="1" stroke="currentColor" stroke-width="2"/>
        <rect x="13" y="13" width="9" height="9" rx="1" stroke="currentColor" stroke-width="2"/>
      </svg>
    {/if}
    <span
      class="lt-type-name logo-label"
      class:clipped={logoLabelClipped}
      title={logoLabelClipped ? activeScopeLabel : undefined}
      bind:this={logoLabelEl}
    >{activeScopeLabel}</span>
    <span class="logo-chevron">
      <CaretDown size={12} weight="bold" />
    </span>
  </button>
  <div class="lt-popover lt-menu scope-dropdown" bind:this={scopeMenuEl}>
      <button class="lt-menu-item scope-option" aria-current={quiltScope === 'local' ? 'true' : undefined} onclick={() => selectScope('local')}>
        {#if getInstanceIconUrl()}
          <img class="quilt-icon-img" src={getInstanceIconUrl()} alt="" width="16" height="16" />
        {:else}
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
            <rect x="2" y="2" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
            <rect x="13" y="2" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
            <rect x="2" y="13" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
            <rect x="13" y="13" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
          </svg>
        {/if}
        <span>{getInstanceName()}</span>
      </button>
      {#if isLoggedIn()}
        <button class="lt-menu-item scope-option" aria-current={quiltScope === 'my' ? 'true' : undefined} onclick={() => selectScope('my')}>
          <House size={16} weight="duotone" />
          <span>My Quilt</span>
        </button>
      {/if}
      {#if otherQuilts.length > 0}
        <div class="lt-menu-label scope-section-label">Connected quilts</div>
        {#each otherQuilts as q (q.url)}
          {@const detail = quiltDetails[q.url]}
          <button
            class="lt-menu-item scope-option"
            onclick={() => selectQuilt(q)}
            title="Opens {detail?.name || q.name || q.url} on its own site"
          >
            <img class="quilt-icon-img" src="{q.url}/api/v1/instance/icon" alt="" width="16" height="16" />
            <span>{detail?.name || q.name || q.url.replace(/^https?:\/\//, '')}</span>
            <span class="scope-doorway"><ArrowSquareOut size={13} weight="bold" /></span>
          </button>
        {/each}
      {/if}
  </div>
</div>

<style>
  /* Liquid Textile's menu (ltMenu); the list is the popover below. */
  .scope-switcher {
    position: relative;
    --lt-z-menu: 200;
    flex-shrink: 0;
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .scope-btn {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px;
    height: 44px;
    border: none;
    background: none;
    color: var(--color-text);
    border-radius: var(--radius);
    white-space: nowrap;
    cursor: pointer;
    transition: background 150ms ease;
  }

  .scope-btn:hover {
    background: var(--color-overlay);
  }

  /* Over the quilt/map the bar paints nothing (GlobalBar's `quilt-mode`),
     so these two ride straight on the canvas — and the wordmark is the
     worst case, white display type that lands on whatever tile happens to
     be under it. Each takes the collapsed rail's chip backdrop, so the
     whole floating cluster matches. */
  :global(.social-layout.quilt-mode) .scope-btn {
    background: color-mix(in srgb, var(--color-bg) 65%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
  }

  :global(.social-layout.quilt-mode) .scope-btn:hover {
    background: color-mix(in srgb, var(--color-bg) 80%, transparent);
  }

  .logo-icon {
    flex-shrink: 0;
    color: var(--color-primary);
  }

  /* Quilt icon (docs/adr/014): the instance's chosen mark in the switcher.
     Hard edges — textile surfaces have zero border-radius. */
  .quilt-icon-img {
    flex-shrink: 0;
    object-fit: cover;
    display: block;
  }

  /* .lt-type-name clips its box at every width, so the line height has to
     leave room for Shantell Sans's descenders (the y and Q of "My Quilt"). */
  .logo-label {
    font-size: 1.05rem;
    color: var(--color-text);
    line-height: 1.3;
  }

  /* Narrow bars keep the quilt's name but let it give way: the switcher
     shrinks in the row instead of pushing the right cluster, and a name
     longer than its room fades out at the right edge. The fade is a mask,
     not a wash of the bar's colour, so it holds in both themes and over
     the quilt, and it replaces .lt-type-name's ellipsis rather than fading
     one. */
  @media (max-width: 900px) {
    .scope-switcher,
    .scope-btn {
      flex-shrink: 1;
      min-width: 0;
    }

    .logo-label {
      min-width: 0;
      overflow: hidden;
      white-space: nowrap;
      text-overflow: clip;
    }

    .logo-label.clipped {
      -webkit-mask-image: linear-gradient(to right, #000 calc(100% - 2rem), transparent);
      mask-image: linear-gradient(to right, #000 calc(100% - 2rem), transparent);
    }
  }

  /* A phone's bar: the name is part of the chrome, so it gets the room
     first (GitHub issue 571). Signed out, "Lancaster Patchwork" lost its
     last four letters at 390px to padding nobody would miss. The type
     steps down a little and the switcher's own padding gives way before
     the fade above has to. */
  @media (max-width: 480px) {
    .scope-btn {
      gap: 6px;
      padding: 10px 6px;
    }

    .logo-label {
      font-size: 0.95rem;
    }
  }

  @media (max-width: 374px) {
    .logo-label {
      font-size: 0.9rem;
    }
  }

  /* Beside the search pill the name gets a share of the row, not all of
     it, so a long one cannot squeeze the search out. */
  @media (min-width: 769px) and (max-width: 900px) {
    .logo-label {
      max-width: 11rem;
    }
  }

  .logo-chevron {
    display: flex;
    flex-shrink: 0;
    color: var(--color-text-muted);
    margin-left: -2px;
    transition: transform 150ms ease;
  }

  .scope-btn:global([aria-expanded="true"]) .logo-chevron {
    transform: rotate(180deg);
  }

  .scope-section-label {
    border-top: 1px solid var(--color-border);
    margin-top: 4px;
  }

  .scope-doorway {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    color: var(--color-text-muted);
  }

  /* A mark, a name, and for another quilt a doorway, read left to right. */
  .scope-option {
    justify-content: flex-start;
    gap: 8px;
  }

  .scope-option svg {
    flex-shrink: 0;
    color: var(--color-text-muted);
  }

  .scope-option[aria-current="true"] svg {
    color: var(--color-primary);
  }
</style>
