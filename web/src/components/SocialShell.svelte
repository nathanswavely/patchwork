<script>
  /**
   * Discovery shell: the global bar (with the scope switcher and quilt
   * search in its slots) plus the collapsible left rail and mobile pill
   * nav. Workspaces and the admin panel do NOT render inside this — they
   * are full-screen takeovers with their own shells (docs/adr/005).
   */
  import { navigate } from '../stores/router.svelte.js';
  import { scopedPath } from '../lib/scope.js';
  import { patchLinkPath } from '../lib/patchLink.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import {
    getInstanceName,
    setSearchQuery,
    getSubmissionsEnabled,
  } from '../stores/quilt.svelte.js';
  import { getRemoteFollows } from '../stores/multiQuilt.svelte.js';
  import GlobalBar from './GlobalBar.svelte';
  import QuiltScopeSwitcher from './QuiltScopeSwitcher.svelte';
  import CanvasControls from './CanvasControls.svelte';
  import ShellRail from './ShellRail.svelte';
  import ShellSheets from './ShellSheets.svelte';
  import WorkspaceSearch from './WorkspaceSearch.svelte';
  import FilterChips from './FilterChips.svelte';
  import { discoveryFinderProvider, discoveryFinderSearch, DISCOVERY_TYPE_ORDER } from '../lib/finderProviders.js';
  import { ArrowLeft, SidebarSimple } from 'phosphor-svelte';
  import LabelFooter from './LabelFooter.svelte';
  import IntroCard from './IntroCard.svelte';
  import QuiltWalkthrough from './QuiltWalkthrough.svelte';

  let {
    children,
    routeName = 'home',
    quiltScope = 'local',
    // True while a profile is docked at the foot of a phone. The canvas
    // chrome steps aside for it — one temporary overlay at a time
    // (docs/adr/094). SocialHome already does this for the view pill, which
    // sits in the same row; these two are the rest of it, and they used to
    // avoid the collision only by being painted over.
    dockOpen = false,
  } = $props();

  // The search (docs/adr/033): one autocomplete posture on every social
  // page. The discovery corpus is fetched once per shell mount, on first
  // focus. The action row is the only path from typed text to standing
  // narrowing state.
  //
  // Search starts where the person stands. Opened from My Quilt it searches
  // My Quilt and says so, on a chip whose X widens it to the whole quilt for
  // that search; opened anywhere else it searches the whole quilt and shows
  // no control, because there is nothing wider to offer. Widening never
  // moves the page (that is the quilt switcher's job), and the next time
  // search is opened it starts from where the person stands again. A scope
  // is one place with one name, so a quilt beyond this one would be another
  // chip rather than another control.
  let searchScope = $state('local');
  $effect(() => { searchScope = quiltScope; });
  let effectiveSearchScope = $derived(isLoggedIn() ? searchScope : 'local');
  let searchingMine = $derived(effectiveSearchScope === 'my');

  const discoverySources = {
    local: { provider: discoveryFinderProvider('local'), search: discoveryFinderSearch('local') },
    my: { provider: discoveryFinderProvider('my', getRemoteFollows), search: discoveryFinderSearch('my') },
  };
  let discoveryProvider = $derived(discoverySources[effectiveSearchScope].provider);
  let discoverySearch = $derived(discoverySources[effectiveSearchScope].search);

  function showMatchesOnQuilt(q) {
    setSearchQuery(q);
    // Land on the quilt that was searched (docs/adr/035).
    navigate(scopedPath('quilt', effectiveSearchScope));
  }

  // A search that found nothing is the moment someone learns their group
  // isn't here. Carry the query into the form as the name so they don't
  // retype what they just typed; it stays editable for messy queries.
  function suggestPatch(q) {
    mobileSearchOpen = false;
    navigate(`/submit?name=${encodeURIComponent(q)}`);
  }

  // Paste-a-link follow path (docs/adr/024): a patch URL pasted into the
  // search opens that patch's remote card, where Follow lives. Wired as the
  // search's intercept — returning true consumes the input.
  function recognizePatchLink(value) {
    const path = patchLinkPath(value, window.location.host);
    if (!path) return false;
    navigate(path);
    mobileSearchOpen = false;
    return true;
  }

  // Sidebar collapse — persisted, defaults open on wide screens.
  const SIDEBAR_KEY = 'patchwork-sidebar-collapsed';
  let sidebarCollapsed = $state(
    localStorage.getItem(SIDEBAR_KEY) != null
      ? localStorage.getItem(SIDEBAR_KEY) === '1'
      : window.innerWidth < 1024
  );

  function toggleSidebar() {
    sidebarCollapsed = !sidebarCollapsed;
    localStorage.setItem(SIDEBAR_KEY, sidebarCollapsed ? '1' : '0');
  }

  // Quilt routes get the immersive treatment: no bar fill, floating icon rail.
  const quiltRoutes = new Set(['home', 'homeMy', 'patchList', 'map', 'mapMy']);
  let isQuiltRoute = $derived(quiltRoutes.has(routeName));

  // Mobile search: the shelf's search button swaps the top bar for a
  // back-button + search takeover. The search works from any page now —
  // results navigate — so the takeover opens in place, and any navigation
  // (tapping a result, the action row) dismisses it.
  let mobileSearchOpen = $state(false);

  $effect(() => {
    void routeName;
    mobileSearchOpen = false;
  });

  // Mobile canvas filter sheet (docs/adr/033): open-while-using, dismissed
  // when done — never a preference, unlike the chips' collapse state.
  let filterSheetOpen = $state(false);

  function handleWindowClick(e) {
    if (filterSheetOpen && !e.target.closest('.filter-sheet') && !e.target.closest('.filter-fab')) {
      filterSheetOpen = false;
    }
    if (mobileSearchOpen && !e.target.closest('.mobile-search-bar') && !e.target.closest('.rail-search')) {
      mobileSearchOpen = false;
    }
  }
</script>

<svelte:window onclick={handleWindowClick} />

<div class="social-layout" class:quilt-mode={isQuiltRoute}>
  <GlobalBar glass={isQuiltRoute} bordered={!isQuiltRoute} shelfBell>
    {#snippet leading()}
      <button
        class="bar-sidebar-toggle"
        onclick={toggleSidebar}
        title={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
        aria-label={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
      >
        <SidebarSimple size={20} weight={sidebarCollapsed ? 'duotone' : 'fill'} />
      </button>
      <QuiltScopeSwitcher {quiltScope} {routeName} />
    {/snippet}

    {#snippet search()}
      <!-- The search (docs/adr/033): the same autocomplete posture the
           workspace and admin contexts use, over the discovery corpus. -->
      <WorkspaceSearch
        placeholder="Search patches and events…"
        scopedPlaceholder="Search My Quilt…"
        provider={discoveryProvider}
        search={discoverySearch}
        typeOrder={DISCOVERY_TYPE_ORDER}
        actionLabel={(q) => `Show matches on the quilt for “${q}”`}
        onAction={showMatchesOnQuilt}
        suggestLabel={(q) => `Suggest “${q}” as a patch`}
        onSuggest={getSubmissionsEnabled() ? suggestPatch : null}
        intercept={recognizePatchLink}
        scopeLabel={searchingMine ? 'My Quilt' : null}
        onClearScope={() => { searchScope = 'local'; }}
        widerLabel={getInstanceName()}
        emptyLabel="No matches in My Quilt"
        onOpen={() => { searchScope = quiltScope; }}
      />
    {/snippet}
  </GlobalBar>

  <!-- The intro card (CONTEXT.md "Intro card", docs/adr/040): mounted once
       here so it follows every discovery route in this shell. Anonymous
       visitors only, first visit only — see IntroCard.svelte. -->
  <IntroCard {routeName} />

  <!-- The quilt walkthrough (CONTEXT.md "Quilt walkthrough"): the quilt
       only, once per browser, signed in or not. -->
  <QuiltWalkthrough {routeName} />

  <!-- Mobile search takeover: a screen of its own while open, over the
       bar and the shelf, so results are a full-width list with the whole
       height to run in rather than a dropdown hung under a field. The
       back arrow closes it, as does navigating. -->
  {#if mobileSearchOpen}
    <div class="mobile-search-bar" class:with-scope={searchingMine}>
      <button
        type="button"
        class="mobile-search-back"
        onclick={() => { mobileSearchOpen = false; }}
        aria-label="Close search"
        title="Close search"
      >
        <ArrowLeft size={22} weight="bold" />
      </button>
      <WorkspaceSearch
        variant="takeover"
        autofocus
        placeholder="Search patches and events…"
        scopedPlaceholder="Search My Quilt…"
        provider={discoveryProvider}
        search={discoverySearch}
        typeOrder={DISCOVERY_TYPE_ORDER}
        actionLabel={(q) => `Show matches on the quilt for “${q}”`}
        onAction={showMatchesOnQuilt}
        suggestLabel={(q) => `Suggest “${q}” as a patch`}
        onSuggest={getSubmissionsEnabled() ? suggestPatch : null}
        intercept={recognizePatchLink}
        scopeLabel={searchingMine ? 'My Quilt' : null}
        onClearScope={() => { searchScope = 'local'; }}
        widerLabel={getInstanceName()}
        emptyLabel="No matches in My Quilt"
        onOpen={() => { searchScope = quiltScope; }}
      />
    </div>
  {/if}

  <!-- Filter chips over the canvas (docs/adr/033): desktop-only here — the
       row overlays the quilt/map top edge, bounded away from the rail and
       the cards pane. Mobile canvases get the FAB + sheet below. -->
  {#if isQuiltRoute}
    <div class="quilt-chips" class:rail-collapsed={sidebarCollapsed}>
      <FilterChips variant="overlay" />
    </div>
  {/if}

  <!-- Canvas view switcher (docs/adr/074) and the canvas's zoom, together
       at its bottom-right corner. The zoom holds the corner, since it is
       there with or without a map. On a phone the view choice already rides
       the floating pill, so only the zoom stays, above the filter button. -->
  {#if isQuiltRoute}
    <CanvasControls {isQuiltRoute} {quiltScope} {routeName} {dockOpen} />
  {/if}

  <ShellRail {routeName} {quiltScope} {isQuiltRoute} {sidebarCollapsed} bind:mobileSearchOpen />

  <ShellSheets {isQuiltRoute} {dockOpen} bind:filterSheetOpen />

  <!-- Main content area -->
  <main class="social-main" class:quilt-mode={isQuiltRoute} class:rail-collapsed={sidebarCollapsed}>
    {@render children()}
    {#if !isQuiltRoute}
      <LabelFooter variant="page" />
    {/if}
  </main>

  <!-- Desktop attribution strip over the quilt/map (docs/adr/024) -->
  {#if isQuiltRoute}
    <LabelFooter variant="overlay" />
  {/if}
</div>

<style>
  .social-layout {
    min-height: 100vh;
  }

  .bar-sidebar-toggle {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 36px;
    height: 36px;
    border: none;
    background: none;
    border-radius: var(--radius);
    color: var(--color-text-muted);
    cursor: pointer;
    flex-shrink: 0;
    transition: background 150ms ease, color 150ms ease;
  }

  .bar-sidebar-toggle:hover {
    background: var(--color-overlay);
    color: var(--color-text);
  }

  /* Over the quilt/map the bar paints nothing (GlobalBar's `quilt-mode`),
     so these two ride straight on the canvas — and the wordmark is the
     worst case, white display type that lands on whatever tile happens to
     be under it. Each takes the collapsed rail's chip backdrop, so the
     whole floating cluster matches. */
  .social-layout.quilt-mode .bar-sidebar-toggle {
    background: color-mix(in srgb, var(--color-bg) 65%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
  }

  .social-layout.quilt-mode .bar-sidebar-toggle:hover {
    background: color-mix(in srgb, var(--color-bg) 80%, transparent);
  }

  /* --- Filter chips over the canvas (docs/adr/033) --- */
  /* Desktop only: the canvas's top edge, just under the glass bar, bounded
     right of the rail's floating card and left of the cards pane. One row
     at first (FilterChips plans it); "more" wraps the rest in downward. */
  .quilt-chips {
    position: fixed;
    top: 68px; /* clear the glass top bar */
    left: 220px; /* clear the rail's floating glass card (8px + 200px + 12px gap) */
    /* Clear the cards pane, whatever width the reader has set it to
       (docs/adr/111). This used to be a literal 45% — a third copy of a
       number SocialHome wrote twice more, in a file that has no other reason
       to know the pane exists. The fallback keeps the chips honest on any
       route that renders before the surface publishes its width. The
       patch list's card sits 16px inside the pane, so pane width less 4px
       leaves the same 12px between this row (and the card it opens into)
       and the list that the rail keeps on the left. With the pane put away
       its width is 0 and the floor takes over: SocialHome's show-the-list
       button stands at the same top line, 12px in and 32px wide, so 56px
       keeps the 12px gap. */
    right: max(calc(var(--pw-cards-pane-w, 45%) - 4px), 56px);
    z-index: 20; /* the canvas chrome layer — same as the view pill */
  }

  .quilt-chips.rail-collapsed {
    /* The collapsed rail hugs at left 8px, 50px wide (its right edge is
       58px) — keep the same 12px gap the expanded offset has. */
    left: 70px;
  }

  /* Mobile search takeover — sits over the global bar while open. */
  .mobile-search-bar {
    display: none;
  }

  /* ================================================================
     MAIN CONTENT
     ================================================================ */
  /* This is THE gutter for every page in the social shell — the container
     owns it and pages must not re-pad themselves (docs/adr/038, which is
     issue #17's rule made structural after the Label and the legal
     documents both re-padded on top of it anyway). 56px clears the fixed
     global bar. */
  .social-main {
    margin-left: 200px;
    padding: calc(56px + 2rem) var(--pw-gutter) 0;
    /* Foot of the page, all widths, ONE declaration. Two things can sit
       over the bottom of the screen: the mobile tab bar (--lt-chrome-bottom, 0px
       above its breakpoint, so this line is also the desktop 2rem) and the
       intro card. max(), not a sum — the card publishes how much of the
       foot it occupies measured from the viewport bottom, so its number
       already contains the bar's.

       One declaration on purpose. This was two rules — a 2rem/84px pair
       here and an intro-card gutter written as `:global(body) .social-main`
       inside the mobile block — and the body-prefixed one outranked the
       84px on specificity regardless of order. So a phone with no intro
       card up (i.e. anyone signed in) reserved 12px for a 51px bar and
       every non-quilt page ended underneath it. Reserving the foot in one
       place is what keeps that from being re-derivable. */
    padding-bottom: max(calc(var(--lt-chrome-bottom) + 2rem), calc(var(--intro-card-h, 0px) + 12px));
    min-height: 100vh;
    transition: margin-left 150ms ease;
  }

  .social-main.rail-collapsed {
    margin-left: 56px;
  }

  /* Quilt mode: full bleed to the top of the window — the bar paints nothing
     over the canvas — and the rail floats on it. The shorthand is also what
     opts the canvas out of the foot gutter above: a canvas is meant to run
     under the translucent tab bar rather than stop above it, and its own
     chrome clears the bar by --pw-canvas-chrome-bottom instead. */
  .social-main.quilt-mode {
    margin-left: 0;
    padding: 0;
  }

  /* ================================================================
     RESPONSIVE — mobile keeps the bottom pill nav; the bar stays up top
     ================================================================ */
  @media (max-width: 768px) {
    .bar-sidebar-toggle {
      display: none;
    }

    /* The desktop chips overlay yields to the FAB + sheet on mobile. */
    .quilt-chips {
      display: none;
    }

    /* The whole screen, above the bar (60) and the shelf (55). The field
       sits in a 64px head beside the back arrow; WorkspaceSearch's takeover
       variant lays its scope line and its results out against this box. */
    .mobile-search-bar {
      position: fixed;
      inset: 0;
      height: 100dvh;
      z-index: 70;
      display: flex;
      align-items: flex-start;
      gap: 2px;
      padding: 12px 12px 0 4px;
      background: var(--color-surface);
    }

    .mobile-search-back {
      flex-shrink: 0;
      display: flex;
      align-items: center;
      justify-content: center;
      width: 44px;
      height: 40px;
      border: none;
      background: none;
      color: var(--color-text);
      cursor: pointer;
    }

    .social-main {
      margin-left: 0 !important;
    }

    .social-main:not(.quilt-mode) {
      padding-top: calc(56px + 2rem);
    }
  }
</style>
