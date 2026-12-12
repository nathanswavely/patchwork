<script>
  /**
   * Discovery shell: the global bar (with the scope switcher and quilt
   * search in its slots) plus the collapsible left rail and mobile pill
   * nav. Workspaces and the admin panel do NOT render inside this — they
   * are full-screen takeovers with their own shells (docs/adr/005).
   */
  import { navigate } from '../stores/router.svelte.js';
  import { scopedPath, surfaceForRoute } from '../lib/scope.js';
  import { patchLinkPath } from '../lib/patchLink.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import {
    getInstanceName,
    getInstanceIconUrl,
    getNeighborQuilts,
    setSearchQuery,
    getActiveFilterCount,
    getSubmissionsEnabled,
    getInstanceModules,
  } from '../stores/quilt.svelte.js';
  import { switcherQuilts, fetchQuiltInfo, getRemoteFollows } from '../stores/multiQuilt.svelte.js';
  import GlobalBar from './GlobalBar.svelte';
  import { ltMenu } from '../lib/lt.js';
  import WorkspaceSearch from './WorkspaceSearch.svelte';
  import FilterChips from './FilterChips.svelte';
  import { discoveryFinderProvider, discoveryFinderSearch, DISCOVERY_TYPE_ORDER } from '../lib/finderProviders.js';
  import { getUnread } from '../stores/notifications.svelte.js';
  import { ArrowLeft, ArrowSquareOut, Bell, CaretDown, Compass, FunnelSimple, Info, MagnifyingGlass, Minus, Plus, CalendarBlank, SidebarSimple, House } from 'phosphor-svelte';
  import { hasCanvasZoom, canZoomIn, canZoomOut, zoomCanvas } from '../stores/canvasZoom.svelte.js';
  import LabelFooter from './LabelFooter.svelte';
  import IntroCard from './IntroCard.svelte';
  import QuiltIcon from './QuiltIcon.svelte';
  import { getLabel, loadLabel, formatMoney } from '../stores/label.svelte.js';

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

  let scopeMenuEl = $state(null);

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

  // The canvas view switcher (docs/adr/074). Quilt/Map changes the canvas, so
  // it lives on the canvas — it used to sit in the cards header, which is the
  // list's, and named a choice the list has no stake in.
  let mapEnabled = $derived(getInstanceModules().map !== false);
  let onMapSurface = $derived(surfaceForRoute(routeName) === 'map');

  // The Label's mobile affordance (docs/adr/023): the quilt view has no
  // scroll end for a footer and the rail owns the bottom edge, so a small
  // info button opens a summary sheet instead.
  let labelSheetOpen = $state(false);
  let label = $derived(getLabel());
  $effect(() => { loadLabel(); });
  $effect(() => {
    // Leaving the quilt view closes the sheet.
    if (!isQuiltRoute) labelSheetOpen = false;
  });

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
  $effect(() => {
    // Leaving the canvas closes the sheet, like the label sheet.
    if (!isQuiltRoute) filterSheetOpen = false;
  });

  // Nav items for the sidebar. Patches and Events carry scope: moving
  // between surfaces keeps the quilt you're in (docs/adr/035), so their
  // hrefs are computed from the current scope rather than fixed.
  // Three places. On a phone the bottom bar adds Search beside them, and
  // Notifications signed in or About signed out: five, where it carried
  // six (GitHub issue 582). Dashboard is the person's own page and moved to
  // the user menu at every width.
  const navItems = [
    { id: 'patches', label: 'Patches', surface: 'quilt', icon: QuiltIcon,
      routes: ['home', 'homeMy', 'quilt', 'patchList', 'map', 'mapMy'] },
    { id: 'events', label: 'Events', surface: 'events', icon: CalendarBlank,
      routes: ['eventList', 'eventListMy', 'eventDetail'] },
    // Discovery mode's standing door (docs/adr/075). Its absence was the
    // reason nobody could return to the flow — not forgetfulness.
    { id: 'discover', label: 'Discover', href: '/discover', icon: Compass,
      routes: ['discover'] },
  ];

  function navHref(item) {
    return item.surface ? scopedPath(item.surface, quiltScope) : item.href;
  }

  let activeNavId = $derived.by(() => {
    for (const item of navItems) {
      if (item.routes.includes(routeName)) return item.id;
    }
    if (routeName.startsWith && routeName.includes('patch')) return 'patches';
    return null;
  });

  function handleNav(e, href) {
    e.preventDefault();
    navigate(href);
  }

  function handleWindowClick(e) {
    if (filterSheetOpen && !e.target.closest('.filter-sheet') && !e.target.closest('.filter-fab')) {
      filterSheetOpen = false;
    }
    if (mobileSearchOpen && !e.target.closest('.mobile-search-bar') && !e.target.closest('.rail-search')) {
      mobileSearchOpen = false;
    }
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
    <div class="canvas-controls" class:dock-open={dockOpen}>
      {#if mapEnabled}
        <div class="canvas-view" role="group" aria-label="Canvas view">
          <a
            href={scopedPath('quilt', quiltScope)}
            class:active={!onMapSurface}
            aria-current={!onMapSurface ? 'page' : undefined}
            onclick={(e) => handleNav(e, scopedPath('quilt', quiltScope))}
          >Quilt</a>
          <a
            href={scopedPath('map', quiltScope)}
            class:active={onMapSurface}
            aria-current={onMapSurface ? 'page' : undefined}
            onclick={(e) => handleNav(e, scopedPath('map', quiltScope))}
          >Map</a>
        </div>
      {/if}
      {#if hasCanvasZoom()}
        <div class="canvas-zoom" role="group" aria-label="Zoom">
          <button
            onclick={() => zoomCanvas(-1)}
            disabled={!canZoomOut()}
            title="Zoom out"
            aria-label="Zoom out"
          ><Minus size={14} weight="bold" /></button>
          <button
            onclick={() => zoomCanvas(1)}
            disabled={!canZoomIn()}
            title="Zoom in"
            aria-label="Zoom in"
          ><Plus size={14} weight="bold" /></button>
        </div>
      {/if}
    </div>
  {/if}

  <!-- ===== SIDEBAR: nav, collapsible ===== -->
  <nav class="sidebar-rail" class:quilt-mode={isQuiltRoute} class:collapsed={sidebarCollapsed}>
    <div class="rail-center">
      {#each navItems as item (item.id)}
        {@const Icon = item.icon}
        <a
          href={navHref(item)}
          class="rail-item"
          class:active={activeNavId === item.id}
          onclick={(e) => handleNav(e, navHref(item))}
          title={item.label}
        >
          <span class="rail-icon"><Icon size={22} weight="duotone" /></span>
          <span class="rail-label">{item.label}</span>
        </a>
      {/each}
      {#if isAuthChecked() && !isLoggedIn()}
        <!-- The standing path to the About page for anonymous visitors —
             it survives the intro card's dismissal, and the sidebar has
             the room the global bar doesn't (docs/adr/040). -->
        <a
          href="/about"
          class="rail-item"
          class:active={routeName === 'about'}
          onclick={(e) => handleNav(e, '/about')}
          title="What is Patchwork?"
        >
          <span class="rail-icon"><Info size={22} weight="duotone" /></span>
          <span class="rail-label">What is Patchwork?</span>
        </a>
      {/if}
      <!-- Mobile only: search swaps the top bar for a search takeover.
           The filter announces itself on the surfaces it narrows (the
           canvas FAB, the events page chips), not here (docs/adr/033). -->
      <button
        class="rail-item rail-search"
        class:active={mobileSearchOpen}
        onclick={() => { mobileSearchOpen = !mobileSearchOpen; }}
        title="Search"
      >
        <span class="rail-icon">
          <MagnifyingGlass size={22} weight="duotone" />
        </span>
        <span class="rail-label">Search</span>
      </button>
      {#if isLoggedIn()}
        <!-- Mobile only: the bar's bell moves onto the shelf, and
             notifications are a page rather than an overlay. -->
        <a
          href="/notifications"
          class="rail-item rail-notif"
          class:active={routeName === 'notifications'}
          onclick={(e) => handleNav(e, '/notifications')}
          title="Notifications"
        >
          <span class="rail-icon">
            <Bell size={22} weight="duotone" />
            {#if getUnread() > 0}
              <span class="lt-count lt-count-corner lt-tone-error rail-badge">{getUnread() > 99 ? '99+' : getUnread()}</span>
            {/if}
          </span>
          <span class="rail-label">Notifications</span>
        </a>
      {/if}
    </div>
  </nav>

  <!-- Mobile only, quilt/map only: the Label's info button. It floats over
       the quilt/map viewport at the bottom-left corner, on the same row as
       the Quilt/Map/List pill — chrome belonging to the canvas, not a
       peer of the nav items in the bottom bar (docs/adr/024).
       Hidden above 768px, where the desktop attribution strip exists. -->
  {#if isQuiltRoute && label?.published && !dockOpen}
    <button
      class="quilt-info-fab"
      class:active={labelSheetOpen}
      onclick={() => { labelSheetOpen = !labelSheetOpen; }}
      title="The Label"
      aria-label="About this quilt"
    >
      <Info size={20} weight="duotone" />
    </button>
  {/if}

  <!-- Mobile only, quilt/map only: the filter FAB, opposite the info button
       on the right — same floating row as the view pill. Its badge is the
       filter's mobile announcement (docs/adr/033). -->
  {#if isQuiltRoute && !dockOpen}
    <button
      class="filter-fab"
      class:active={filterSheetOpen}
      onclick={() => { filterSheetOpen = !filterSheetOpen; }}
      title="Filter"
      aria-label="Filter by tag{getActiveFilterCount() > 0 ? `, ${getActiveFilterCount()} active` : ''}"
      aria-expanded={filterSheetOpen}
    >
      <FunnelSimple size={16} weight="bold" />
      {#if getActiveFilterCount() > 0}
        <span class="lt-count lt-count-corner lt-tone-primary filter-fab-badge">{getActiveFilterCount()}</span>
      {/if}
    </button>
  {/if}

  <!-- The filter sheet: chips over the canvas, just above the nav row.
       Open-while-using — the collapse preference never governs a sheet. -->
  {#if filterSheetOpen && isQuiltRoute && !dockOpen}
    <div class="filter-sheet">
      <FilterChips variant="sheet" />
    </div>
  {/if}

  <!-- The Label's mobile summary sheet (docs/adr/023) -->
  {#if labelSheetOpen && label?.published && !dockOpen}
    <div class="label-sheet">
      <div class="label-sheet-head">
        <strong>{getInstanceName()}</strong>
        <button class="label-sheet-close" onclick={() => { labelSheetOpen = false; }} aria-label="Close">✕</button>
      </div>
      <p class="label-sheet-line">
        Stewarded by {(label.stewards || []).map((s) => `@${s.username}`).join(', ')}
      </p>
      {#if label.total_monthly_minor > 0}
        <p class="label-sheet-line">
          About {formatMoney(label.total_monthly_minor, label.currency)}/month to keep running
        </p>
      {/if}
      <!-- Two ways onward, About first: what this is, then who runs it.
           "About" is the user menu's word for the same page, so the two
           agree. -->
      <div class="label-sheet-links">
        <a
          href="/about"
          class="label-sheet-link"
          onclick={(e) => { e.preventDefault(); labelSheetOpen = false; navigate('/about'); }}
        >
          About
        </a>
        <a
          href="/label"
          class="label-sheet-link"
          onclick={(e) => { e.preventDefault(); labelSheetOpen = false; navigate('/label'); }}
        >
          Read the Label &rarr;
        </a>
      </div>
    </div>
  {/if}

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
  .social-layout.quilt-mode .bar-sidebar-toggle,
  .social-layout.quilt-mode .scope-btn {
    background: color-mix(in srgb, var(--color-bg) 65%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
  }

  .social-layout.quilt-mode .bar-sidebar-toggle:hover,
  .social-layout.quilt-mode .scope-btn:hover {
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

  /* Canvas chrome on the same floating layer: the canvas's bottom-right
     corner, against the cards pane's edge. It stands above the attribution
     strip's line (24px tall at the window's foot) at every width, not only
     when the pane is put away: the strip is a run of text and outgrows the
     pane on a narrow window, and a switch that hopped when the pane moved
     would be one more thing to find again. */
  .canvas-controls {
    position: fixed;
    right: calc(var(--pw-cards-pane-w, 45%) + 16px);
    bottom: 36px;
    z-index: 20;
    display: flex;
    gap: 8px;
  }

  /* The switch and the zoom wear one glass pill each, as tall as the
     filter chips at the canvas's top edge (app.css). */
  .canvas-view,
  .canvas-zoom {
    display: flex;
    height: var(--pw-canvas-control-h);
    gap: 3px;
    padding: 3px;
    border-radius: 999px;
    background: var(--color-glass);
    backdrop-filter: blur(12px) saturate(1.2);
    -webkit-backdrop-filter: blur(12px) saturate(1.2);
    box-shadow: 0 2px 12px var(--color-shadow);
  }

  .canvas-view a {
    display: flex;
    align-items: center;
    padding: 0 12px;
    border-radius: 999px;
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-text-muted);
    text-decoration: none;
    transition: background 150ms ease, color 150ms ease;
  }

  .canvas-view a:hover {
    color: var(--color-text);
  }

  .canvas-view a.active {
    background: var(--color-surface);
    color: var(--color-text);
    box-shadow: 0 1px 3px var(--color-shadow);
  }

  /* Round, as tall as a switch option, so the two pills share a line. */
  .canvas-zoom button {
    display: flex;
    align-items: center;
    justify-content: center;
    aspect-ratio: 1;
    padding: 0;
    border: none;
    border-radius: 999px;
    background: none;
    color: var(--color-text-muted);
    cursor: pointer;
    transition: background 150ms ease, color 150ms ease;
  }

  .canvas-zoom button:hover:not(:disabled) {
    background: var(--color-surface);
    color: var(--color-text);
  }

  .canvas-zoom button:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .quilt-chips.rail-collapsed {
    /* The collapsed rail hugs at left 8px, 50px wide (its right edge is
       58px) — keep the same 12px gap the expanded offset has. */
    left: 70px;
  }

  /* The FAB and sheet are the mobile canvas home — hidden on desktop. */
  .filter-fab {
    display: none;
  }
  .filter-sheet {
    display: none;
  }

  /* ================================================================
     SIDEBAR — nav items, collapsible
     ================================================================ */
  .sidebar-rail {
    position: fixed;
    top: 56px;
    left: 0;
    bottom: 0;
    width: 200px;
    z-index: 55;
    display: flex;
    flex-direction: column;
    padding: 12px 8px;
    background: var(--color-surface);
    border-right: 1px solid var(--color-border);
    transition: width 150ms ease;
  }

  .sidebar-rail.collapsed {
    width: 56px;
  }

  /* Over the quilt, collapsed: no panel, items float as chips.
     Expanded over the quilt: the same chip backdrop widened into a *card*
     with a border on all four sides — one recipe for the bar chips, the
     rail chips, and this panel, so the floating chrome reads as one
     family — a little denser here (78% vs 65%), because the panel covers
     enough canvas that the chips' alpha let tile labels ghost up behind
     its own. (--color-glass is 0.92 alpha, which is a wall, not glass; it
     left the panel as the last opaque band once the bar stopped painting.)
     The quilt/map routes have no shell
     borders — the bar paints nothing — so a full-height drawer has
     nothing to butt against and reads as a stray panel. Inset from the left
     and sized to hug its items (bottom: auto), it reads as chrome floating
     over the canvas, like the view pill. Top stays at 56px so the items sit
     at the same height they do collapsed — toggling must not shift them
     vertically. The left inset is 8px, not a round 12: that is the bar's
     own left padding, so the card's edge lines up under the sidebar toggle
     that opened it instead of sitting a few pixels to its right. */
  .sidebar-rail.quilt-mode {
    top: 56px;
    left: 8px;
    bottom: auto;
    background: color-mix(in srgb, var(--color-bg) 78%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 2px 12px var(--color-shadow);
  }

  /* Collapsed over the quilt the panel dissolves, but the geometry stays
     the hugged card's (left inset, bottom: auto) — NOT full height. The
     hover peek below must only change width; if hovering also moved or
     shrank the box, the cursor could land outside the new bounds, ending
     :hover and snapping the box back under the cursor — an open/close
     flicker loop. Height-hugging also keeps the quilt clickable below
     the chips.

     Collapsed there is no card edge, so the chip is the edge: it drops the
     left padding and sits at 8px, the same column as the sidebar toggle
     above it. Width hugs one chip (42px) plus the right padding. */
  .sidebar-rail.quilt-mode.collapsed {
    top: 56px;
    left: 8px;
    bottom: auto;
    width: 50px;
    padding-left: 0;
    background: transparent;
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
    border: none;
    border-radius: 0;
    box-shadow: none;
  }

  .rail-center {
    display: flex;
    flex-direction: column;
    gap: 4px;
    flex: 1;
  }

  /* The Label's info button and sheet are mobile-only (docs/adr/023):
     desktop already has the attribution strip over the quilt. Deliberate —
     do not "fix" this into showing on desktop. */
  .quilt-info-fab {
    display: none;
  }
  .label-sheet {
    display: none;
  }

  .rail-label {
    white-space: nowrap;
    font-size: 0.85rem;
    font-weight: 500;
    padding-right: 4px;
  }

  .sidebar-rail.collapsed .rail-label {
    display: none;
  }

  /* Peek: hovering the collapsed rail overlays the expanded panel without
     shifting the layout — main keeps its collapsed margin, so this floats. */
  .sidebar-rail.collapsed:hover {
    width: 200px;
    box-shadow: 4px 0 24px var(--color-shadow);
  }

  .sidebar-rail.collapsed:hover .rail-label {
    display: inline;
  }

  /* Over the quilt the peek brings the panel with it, and the
     individual chip backdrops give way to the panel's — same recipe, so
     the handoff is invisible except for the widening. Width is the ONLY
     geometry hover may change (see the collapsed rule above). */
  .sidebar-rail.quilt-mode.collapsed:hover {
    padding-left: 8px; /* the card is back, and its items keep off its edge */
    background: color-mix(in srgb, var(--color-bg) 78%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 2px 12px var(--color-shadow);
  }

  .sidebar-rail.quilt-mode.collapsed:hover .rail-item {
    background: none;
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
    align-self: stretch;
  }

  .sidebar-rail.quilt-mode.collapsed:hover .rail-item:hover {
    background: var(--color-overlay);
  }

  .sidebar-rail.quilt-mode.collapsed:hover .rail-item.active {
    background: color-mix(in srgb, var(--color-primary) 12%, transparent);
  }

  .rail-item {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px;
    border: none;
    background: none;
    border-radius: var(--radius);
    color: var(--color-text-muted);
    cursor: pointer;
    text-decoration: none;
    transition: background 150ms ease, color 150ms ease;
    min-height: 44px;
  }

  /* Collapsed over the quilt, the chips need their own backdrop */
  .sidebar-rail.quilt-mode.collapsed .rail-item {
    background: color-mix(in srgb, var(--color-bg) 65%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    align-self: flex-start;
  }

  .rail-item:hover {
    background: var(--color-overlay);
    color: var(--color-text);
    text-decoration: none;
  }

  .sidebar-rail.quilt-mode.collapsed .rail-item:hover {
    background: color-mix(in srgb, var(--color-bg) 80%, transparent);
  }

  .rail-item.active {
    color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 12%, transparent);
  }

  .sidebar-rail.quilt-mode.collapsed .rail-item.active {
    background: color-mix(in srgb, var(--color-primary) 15%, color-mix(in srgb, var(--color-bg) 65%, transparent));
  }

  .rail-icon {
    display: flex;
    flex-shrink: 0;
    position: relative;
  }

  /* Notifications live in the global bar on desktop and search lives in
     the bar's search slot; both shelf items are mobile-only (see the
     media query). */
  .rail-notif,
  .rail-search {
    display: none;
  }

  .rail-item.rail-search {
    font-family: inherit;
  }

  /* Mobile search takeover — sits over the global bar while open. */
  .mobile-search-bar {
    display: none;
  }

  .rail-badge {
    top: -4px;
    right: -8px;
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

    /* Only the zoom, stood on its side above the filter button, in the
       button's width and ground. The filter sheet (z-index 56) opens over
       it, and a docked profile puts it away with the rest of the row. */
    .canvas-controls {
      right: 12px;
      bottom: calc(var(--pw-canvas-chrome-bottom) + 44px);
    }

    .canvas-controls.dock-open,
    .canvas-view {
      display: none;
    }

    /* Plus on top, the way a vertical zoom reads. Each button fills the
       36px width, the filter button's size, rather than the desktop's
       26px. */
    .canvas-zoom {
      flex-direction: column-reverse;
      width: 36px;
      height: auto;
      padding: 0;
      gap: 0;
      border: 1px solid color-mix(in srgb, var(--color-text-muted) 45%, transparent);
      background: var(--color-surface);
      backdrop-filter: none;
      -webkit-backdrop-filter: none;
      box-shadow: none;
    }

    /* Filter FAB: opposite the info button, same floating row as the view
       pill — canvas chrome, right where the thumb lives. */
    /* Styled like the desktop chips-toggle — an outlined circle, not the
       glass-highlight treatment the info button wears. */
    .filter-fab {
      display: flex;
      align-items: center;
      justify-content: center;
      position: fixed;
      right: 12px;
      bottom: var(--pw-canvas-chrome-bottom);
      z-index: 20; /* same floating layer as the view pill and info button */
      width: 36px;
      height: 36px;
      padding: 0;
      /* Mixed from text-muted, not --color-border: the dark theme's border
         color disappears against the dark canvas, and a floating circle
         with no visible edge reads as a smudge. */
      border: 1px solid color-mix(in srgb, var(--color-text-muted) 45%, transparent);
      border-radius: 999px;
      background: var(--color-surface);
      color: var(--color-text-muted);
      cursor: pointer;
      transition: border-color 150ms ease, color 150ms ease;
    }

    .filter-fab.active,
    .filter-fab:hover {
      border-color: var(--color-primary);
      color: var(--color-text);
    }

    .filter-fab-badge {
      top: -4px;
      right: -4px;
    }

    /* The filter sheet: rises from the FAB, clearing the floating row so
       its toggle stays visible — the label sheet's geometry. */
    /* A column with a bounded height: the find field stays put and only the
       tag list inside it scrolls (FilterChips' sheet, TagFinder). */
    .filter-sheet {
      display: flex;
      flex-direction: column;
      position: fixed;
      left: 8px;
      right: 8px;
      /* Clear of the floating canvas row (a 36px button plus its 8px gap)
         so the toggle that opened this sheet stays visible. */
      bottom: calc(var(--pw-canvas-chrome-bottom) + 44px);
      z-index: 56; /* just above the rail (55), under the bar (60) */
      background: var(--color-surface);
      border: 1px solid var(--color-border);
      border-radius: 12px;
      box-shadow: 0 8px 24px var(--color-shadow);
      padding: 14px 16px;
      max-height: 45vh;
      overflow: hidden;
    }

    /* Full-width bottom bar. The extra selectors outrank the desktop
       "collapsed over the quilt is fully transparent" rule — on mobile the
       bar always keeps its glass. */
    .sidebar-rail,
    .sidebar-rail.quilt-mode,
    .sidebar-rail.quilt-mode.collapsed,
    .sidebar-rail.quilt-mode.collapsed:hover {
      top: auto;
      bottom: 0;
      left: 0;
      right: 0;
      width: auto !important;
      flex-direction: row;
      padding: 6px 8px calc(6px + env(safe-area-inset-bottom, 0px));
      /* The rail is a bottom tab bar at this width, and it OVERLAYS the
         page — so its height is not left to its contents. It is exactly
         what app.css's --lt-chrome-bottom reserves at the foot of every surface,
         safe area and border included (border-box), which is what makes
         that token a fact rather than a guess about this bar. */
      height: var(--lt-chrome-bottom);
      box-sizing: border-box;
      background: var(--color-glass);
      backdrop-filter: blur(16px);
      -webkit-backdrop-filter: blur(16px);
      border: none;
      border-top: 1px solid var(--color-border);
      border-radius: 0;
      box-shadow: none;
    }

    .rail-center {
      flex-direction: row;
      flex: 1;
      justify-content: space-around;
      gap: 0;
    }

    /* Mobile: the info button floats inside the quilt/map viewport at the
       bottom-left, level with the Quilt/Map/List pill — canvas chrome, not
       a nav item (docs/adr/024). Glass like the pill so it reads as the
       same floating layer. */
    .quilt-info-fab {
      display: flex;
      align-items: center;
      justify-content: center;
      position: fixed;
      left: 12px;
      bottom: var(--pw-canvas-chrome-bottom);
      z-index: 20; /* same floating layer as the view pill, under the rail (55) */
      width: 36px;
      height: 36px;
      padding: 0;
      border: none;
      border-radius: 999px;
      background: var(--color-glass);
      backdrop-filter: blur(16px);
      -webkit-backdrop-filter: blur(16px);
      box-shadow: 0 2px 12px var(--color-shadow);
      color: var(--color-text);
      opacity: 0.85;
      cursor: pointer;
    }
    .quilt-info-fab.active,
    .quilt-info-fab:hover {
      opacity: 1;
    }

    /* The Label's summary sheet: rises from the info button, clearing the
       floating row (button + view pill) so its toggle stays visible. */
    .label-sheet {
      display: block;
      position: fixed;
      left: 8px;
      right: 8px;
      /* Clear of the floating canvas row (a 36px button plus its 8px gap)
         so the toggle that opened this sheet stays visible. */
      bottom: calc(var(--pw-canvas-chrome-bottom) + 44px);
      z-index: 56; /* just above the rail (55), under the bar (60) */
      background: var(--color-surface);
      border: 1px solid var(--color-border);
      border-radius: 12px;
      box-shadow: 0 8px 24px var(--color-shadow);
      padding: 14px 16px;
    }
    .label-sheet-head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      margin-bottom: 6px;
    }
    .label-sheet-close {
      background: none;
      border: none;
      color: var(--color-text);
      opacity: 0.6;
      cursor: pointer;
      padding: 2px 6px;
    }
    .label-sheet-line {
      margin: 0 0 4px;
      font-size: 0.85rem;
    }
    /* Two links side by side, each a full thumb's height and at least
       half the row apart, so neither is hit for the other at 360px. */
    .label-sheet-links {
      display: flex;
      flex-wrap: wrap;
      gap: 4px 24px;
      margin-top: 4px;
    }
    .label-sheet-link {
      display: inline-flex;
      align-items: center;
      min-height: var(--lt-target);
      font-size: 0.85rem;
      font-weight: 600;
      color: var(--color-primary);
      text-decoration: none;
    }

    .rail-notif,
    .rail-search {
      display: flex;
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

    .rail-label {
      display: none !important;
    }

    .rail-item {
      padding: 8px 12px;
      min-height: unset;
      background: none !important;
      backdrop-filter: none !important;
      -webkit-backdrop-filter: none !important;
      border-radius: 999px;
    }

    .rail-item:hover {
      background: var(--color-overlay) !important;
    }

    .rail-item.active {
      background: color-mix(in srgb, var(--color-primary) 15%, transparent) !important;
    }

    .social-main {
      margin-left: 0 !important;
    }

    .social-main:not(.quilt-mode) {
      padding-top: calc(56px + 2rem);
    }
  }
</style>
