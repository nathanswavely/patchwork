<script>
  import { SidebarSimple } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { navigate, replaceRoute } from '../stores/router.svelte.js';
  import { scopedPath, surfaceForRoute } from '../lib/scope.js';
  import { canHover } from '../stores/viewport.svelte.js';
  import { hideCanvasZoom } from '../stores/canvasZoom.svelte.js';
  import { quiltOrder } from '../lib/quiltLayout.js';
  import { remoteHost, remoteFollowToPatch, filterPatches } from '../lib/socialHomeList.js';
  import { showsOpenSquare, OPEN_SQUARE_HREF } from '../lib/openSquare.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { notFollowingYet } from '../lib/notFollowing.js';
  import {
    getSelectedTags,
    getSearchQuery,
    getInstanceModules,
    resetFilters,
    getNotFollowingOnly,
    toggleNotFollowingOnly,
    offerNotFollowingInSheet,
    getListOrder,
    getInViewOnly,
    isPaneHidden,
    togglePaneHidden,
    paneWidthCSS,
    paneFraction,
  } from '../stores/quilt.svelte.js';
  import { getRemoteFollows } from '../stores/multiQuilt.svelte.js';
  import QuiltCanvas from '../components/QuiltCanvas.svelte';
  import MapView from '../components/MapView.svelte';
  import { placedLocationsOf } from '../lib/patchLocations.js';
  import DockedProfile from '../components/DockedProfile.svelte';
  import SocialHomeMobileHeader from '../components/SocialHomeMobileHeader.svelte';
  import SocialHomeCardsPanel from '../components/SocialHomeCardsPanel.svelte';

  let {
    quiltScope = 'local',
    routeName = 'home',
    // The patch docked over this surface, if any: App holds the address,
    // this surface knows which of its edges it can spare (docs/adr/094).
    dockedSlug = null,
    dockedHost = null,
    onDockClose = () => {},
  } = $props();


  // Scope-aware surface targets (docs/adr/035): the quilt/map toggles stay
  // in the scope you're already in — `/` vs `/my`, `/map` vs `/map/my`.
  let quiltPath = $derived(scopedPath('quilt', quiltScope));
  let mapPath = $derived(scopedPath('map', quiltScope));

  // --- Map view (the module gates the toggle and route) ---
  let mapEnabled = $derived(getInstanceModules().map !== false);
  let showMap = $derived(surfaceForRoute(routeName) === 'map' && mapEnabled);

  // --- Map view data (full node records carry lat/lng; the tree doesn't) ---
  let mapCenter = $state(null);
  let mapRadius = $state(10);

  async function loadMapData() {
    try {
      // The map reads the same source as the cards and the quilt. It used to
      // load `nodes?limit=500`, whose payload carries neither tags nor
      // counts — so every marker fell back to the quilt mark for want of a
      // motif, and patchActivity was zero for every patch, quietly making
      // label priority, marker stacking and cluster anchoring arbitrary
      // (docs/adr/078). One source also means the map and the cards can
      // never disagree about what a patch is.
      const instance = await api('instance');
      if (instance.geography) {
        mapCenter = { lat: instance.geography.latitude, lng: instance.geography.longitude };
        mapRadius = instance.geography.radius || 10;
      }
    } catch {
      mapCenter = null;
    }
  }

  let mapNodesFiltered = $derived(filterPatches(mapNodes, getSelectedTags(), getSearchQuery()));

  let winW = $state(window.innerWidth);

  // Which form the dock takes is a fact about the room, and this surface
  // measures the room already — the same width the inset below reads.
  // Below the breakpoint there is no room beside the canvas, so a profile
  // docks at its foot; above it, the cards pane's slot is a profile wide
  // (docs/adr/094).
  let dockForm = $derived(winW <= 768 ? 'sheet' : 'panel');

  // --- Whether the cards pane is shown (docs/adr/111) ---
  // The reader's bit, and the one actually in force. They differ in exactly
  // one case: a docked profile takes the pane's slot (docs/adr/094), and a
  // zero-width slot is no slot. So hidden yields while a profile is docked,
  // and the stored bit is left alone — dismissing returns the pane to hidden.
  // The room makes space for what was asked for without overwriting what was
  // chosen.
  let dockNeedsPane = $derived(!!dockedSlug && dockForm === 'panel');
  let paneHidden = $derived(winW > 768 && isPaneHidden() && !dockNeedsPane);

  // On desktop the cards pane floats over the right of the canvas, so the
  // quilt centers itself in the remaining left portion. On mobile the panes
  // toggle full-screen instead — no inset, and no control either.
  let quiltInset = $derived(winW <= 768 ? 0 : paneFraction(paneHidden));

  // The desktop filter chips stand along the canvas's top edge, one row
  // under the glass bar (SocialShell); the quilt fits below them. Mobile
  // has no top row: its chips are a sheet.
  let quiltInsetTop = $derived(winW <= 768 ? 0 : 40);

  // The one published fact (docs/adr/111). `.cards-pane` sizes from it, the
  // shell's filter chips clear their right edge with it, and the control
  // parks against it — 45% used to be a literal in three places across two
  // files, agreeing by luck. Set on the document element because the chips
  // live in SocialShell, which is not this component's parent in any sense it
  // could pass a prop through.
  $effect(() => {
    const w = winW <= 768 ? '100%' : paneWidthCSS(paneHidden);
    document.documentElement.style.setProperty('--pw-cards-pane-w', w);
  });

  let paneButtonLabel = $derived(paneHidden ? 'Show the patch list' : 'Hide the patch list');

  // The button is only ever offered while the reader's bit is the one in
  // force: in the list's card, or on the canvas once the list is put away.
  // While a profile is docked there is no button at all — the pane is open
  // for the profile, not by the reader's choice, and its dismiss is the
  // control that ends that state. A toggle there would flip a stored bit
  // nobody can see: with a profile docked over a pane the reader had hidden,
  // the bit says hidden while the pane is visibly open, and a press would
  // set it to *shown* and change nothing on screen.
  function paneButtonPress() {
    togglePaneHidden();
  }

  // Mobile view toggle. 'main' shows the full-bleed background pane (quilt
  // OR map, per the route); 'list' shows the patch cards. Quilt-vs-map stays
  // driven by the route so deep links and the desktop toggle agree.
  let mobileView = $state('main'); // 'main' or 'list'

  // The List view covers the canvas without unmounting it, so the zoom
  // buttons would drive something nobody can see.
  $effect(() => {
    hideCanvasZoom(winW <= 768 && mobileView === 'list');
    return () => hideCanvasZoom(false);
  });

  // --- Patch list data ---
  let allPatches = $state([]);

  // The row this surface already has for the docked patch, handed on so a
  // tap paints on the first frame rather than waiting for a request
  // (docs/adr/094). Absent — a slug not in the fetched set, or a set still
  // in flight — the dock's head fetches like any cold load.
  let dockedSeed = $derived.by(() => {
    if (!dockedSlug) return null;
    return allPatches.find((p) => (
      p.slug === dockedSlug
      && (dockedHost ? remoteHost(p._source || '') === dockedHost : !p._source)
    )) || null;
  });
  // Affinity links from the same tree response the canvas reads. Quilt order
  // is computed from them, so the list and the canvas are ordering on
  // identical inputs rather than on two ideas of the same thing.
  let affinityData = $state([]);
  let loading = $state(true);

  // Placed patches, from the list the cards already loaded.
  let mapNodes = $derived(allPatches.filter((p) => placedLocationsOf(p).length > 0));

  // Patch ids the canvas last reported as inside its viewport (docs/adr/074).
  // Null until a canvas has reported: "no layout yet" is not "nothing in
  // view", and treating them alike blinks the list empty on load.
  let inViewIds = $state(null);

  function reportInView(ids) {
    inViewIds = new Set(ids);
  }

  // A surface change invalidates the report: the quilt's viewport says nothing
  // about the map's, and the two canvases never both exist. Clearing to null
  // rather than to an empty set means the list shows everything until the new
  // canvas reports, instead of blinking empty on the way across.
  $effect(() => {
    void showMap;
    inViewIds = null;
  });

  // The canvas's race, on the list's side: a load overtaken by a scope
  // change drops its answer rather than filling the list with the wrong quilt.
  let loadSeq = 0;

  async function loadPatches() {
    const seq = ++loadSeq;
    const scope = quiltScope;
    loading = true;
    try {
      const resp = await api(`nodes/tree${scope === 'my' ? '?scope=my' : ''}`);
      if (seq !== loadSeq) return;
      const tree = resp.tree || resp;
      allPatches = tree.children || [];
      affinityData = resp.affinity || [];
      if (scope === 'my') {
        const remote = getRemoteFollows().map(remoteFollowToPatch);
        allPatches = [...allPatches, ...remote];
      }
    } catch {
      if (seq !== loadSeq) return;
      allPatches = [];
      affinityData = [];
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  $effect(() => {
    void quiltScope;
    void getRemoteFollows().length;
    loadPatches();
  });

  // Narrowed by the filter (docs/adr/022): tags OR together, the search chip
  // matches name or description. This is the set the canvas lays out, so it is
  // also the set quilt order is computed from.
  let narrowed = $derived(filterPatches(allPatches, getSelectedTags(), getSearchQuery()));

  // Quilt order (docs/adr/074): the list reads the quilt. The order is the
  // layout engine's own placement pass over the same patches the canvas is
  // showing — largest tile at the centre, then outward by affinity — so the
  // two panes agree, including after a filter re-sews the quilt. It makes no
  // ranking claim of its own; it surfaces the one already drawn on screen.
  //
  // Remote follows (My Quilt, docs/adr/024) carry no affinity links and hold
  // no tile in the home layout, so they keep the tail rather than being
  // handed a place in a quilt they are not part of.
  let sorted = $derived.by(() => {
    const list = narrowed;
    if (getListOrder() === 'alpha') {
      return [...list].sort((a, b) => (a.name || '').localeCompare(b.name || ''));
    }
    // Recently added (docs/adr/074) asks how new a patch is to the quilt, and
    // answers with when its community arrived if one has, or when its listing
    // appeared if not.
    //
    // Two different questions live near each other here, and conflating them
    // is what this fallback fixes. `activated_at` answers "when did a
    // community arrive" — the bulletin's question (docs/adr/076), and
    // deliberately unanswerable for a directory listing nobody has claimed.
    // An ordering asks the looser question, which every patch can answer.
    // They coincide for a patch someone created, differ for one that was
    // claimed (the listing predates the arrival, and the arrival is the newer
    // fact), and only `created_at` exists for a listing.
    //
    // Ordering by arrival alone sent 47 of the reference instance's 52
    // patches to the tail as undated, throwing away the real story that 24
    // arrived on launch day and 22 more over the following month.
    if (getListOrder() === 'recent') {
      const newness = (p) => p.activated_at || p.created_at || '';
      return [...list].sort(
        (a, b) => newness(b).localeCompare(newness(a))
          || (a.name || '').localeCompare(b.name || '')
      );
    }
    const home = list.filter(p => !p._source);
    const remote = list.filter(p => p._source);
    const rank = new Map(quiltOrder(home, affinityData).map((id, i) => [id, i]));
    const place = (p) => rank.has(p.id) ? rank.get(p.id) : Number.MAX_SAFE_INTEGER;
    return [...home].sort((a, b) => place(a) - place(b)).concat(remote);
  });

  // The in-view lens is available only where both panes are on screen at
  // once. Below the breakpoint the panes *toggle* (mobileView), so there
  // would be no canvas beside the list to see the lens working — narrowing
  // a list from a viewport nobody can see is the silent-lens failure
  // docs/adr/022 exists to prevent.
  // This is an absence, not a second behaviour: the lens needs two visible
  // panes, and mobile has one.
  //
  // The hidden stop is that same case at desktop width (docs/adr/111), so the
  // gate grows a second term rather than a second behaviour: there is no list
  // to narrow and no header for the toggle to live in. Suspended and not
  // cleared — the store keeps the setting, exactly as the mobile gate does,
  // because it is the reader's and not this surface's to discard.
  let lensAvailable = $derived(winW > 768 && !paneHidden);
  let inViewActive = $derived(lensAvailable && getInViewOnly());

  // "Not following yet" (issue #579): a second list-only lens. Offered to a
  // signed-in reader on the whole quilt; on My Quilt every row is one they
  // hold, so it could only empty the list and is suspended there, kept and
  // not cleared, the way the in-view lens is on mobile. Signed out there is
  // no standing to read and the control is absent.
  let notFollowingAvailable = $derived(isLoggedIn() && quiltScope !== 'my');
  let notFollowingActive = $derived(notFollowingAvailable && getNotFollowingOnly());
  // Patches followed from a card while the lens is on stay in the list
  // until it is next switched (lib/notFollowing.js).
  let keptWhileNarrowed = $state(new Set());
  function pressNotFollowing() {
    toggleNotFollowingOnly();
  }
  // Switched here or in the phone's filter sheet, where the lens lives
  // while the List view is showing.
  $effect(() => { getNotFollowingOnly(); keptWhileNarrowed = new Set(); });
  $effect(() => {
    offerNotFollowingInSheet(winW <= 768 && mobileView === 'list' && notFollowingAvailable);
    return () => offerNotFollowingInSheet(false);
  });
  // The list in order: every patch the filter left, or with the lens on,
  // the ones the reader does not hold yet. The in-view lens narrows this.
  let ordered = $derived(
    notFollowingActive ? notFollowingYet(sorted, { kept: keptWhileNarrowed }) : sorted
  );

  let filtered = $derived.by(() => {
    if (!inViewActive || !inViewIds) return ordered;
    const ids = inViewIds;
    return ordered.filter(p => ids.has(p.id));
  });

  // The open square's card (lib/openSquare.js): the list's half of the
  // square the quilt lays beside a thin My Quilt. Only while nothing narrows
  // the list, the same rule the canvas keeps, so the two panes agree.
  let showOpenCard = $derived(
    showsOpenSquare(quiltScope, allPatches.length) && filtered.length === allPatches.length
  );

  // Where the docked profile grows from (docs/adr/094): the card the reader
  // clicked, measured before the list gives way to the profile. A click on
  // the canvas has no card, so the profile simply arrives.
  let dockOrigin = $state(null);

  function handlePatchCardClick(patch) {
    const rect = document.querySelector(`[data-patch-id="${CSS.escape(patch.id)}"]`)?.getBoundingClientRect();
    dockOrigin = rect ? { left: rect.left, top: rect.top, width: rect.width, height: rect.height } : null;
    openPatch(patch.slug, patch._source || null);
  }

  // --- Card corner: the user's relationship to each patch ---
  // admin → "Manage" chip (link to workspace); member → "Member" chip;
  // pending request → "Requested" chip; follower/none → follow heart that
  // actually follows.
  //
  // Each row of the tree states the viewer's own standing (viewer_standing),
  // the way the patch payload states membership_role. The chips used to look
  // it up in the membership store, built from the first page of me/nodes, so
  // a person in more than twenty patches saw "Follow" on the patches they
  // followed last. A pending request is its own standing, not membership:
  // it gets its own chip, because the follow heart would 409.
  //
  // The canvas still takes a slug → role map, for active standing only.
  const ROLE_STANDINGS = new Set(['admin', 'member', 'follower']);
  let roles = $derived(new Map(
    allPatches
      .filter((p) => !p._source && ROLE_STANDINGS.has(p.viewer_standing))
      .map((p) => [p.slug, p.viewer_standing]),
  ));

  // A follow or unfollow from a card flips that row's standing at once,
  // rather than waiting on a refetch of the whole tree.
  // The docked profile reports the same thing after a follow or a request
  // made inside it.
  function setStanding(slug, standing) {
    const next = standing || undefined;
    const row = allPatches.find((p) => !p._source && p.slug === slug);
    if (!row || row.viewer_standing === next) return;
    // Under "Not following yet" the card just acted on stays put.
    if (notFollowingActive && next) keptWhileNarrowed = new Set(keptWhileNarrowed).add(row.id);
    allPatches = allPatches.map((p) => (p === row ? { ...p, viewer_standing: next } : p));
  }

  // A preview costs a gesture the device can spare (docs/adr/078). With a
  // pointer, hover previews and a click opens; without one there is a
  // single gesture, and it opens. What opening lands on is no longer this
  // surface's business: it navigates to the patch's address, and the room
  // decides whether that address is a page or a profile docked over this
  // surface (docs/adr/094). The sheet, its two heights and its pull live
  // in the dock, which is the thing being pulled.
  let hasPointer = $derived(canHover());

  // The previewed patch, shared by both surfaces: whichever one the pointer
  // is over sets it, and both render emphasis from it (docs/adr/078). One
  // id rather than one per surface, because "the thing being pointed at" is
  // a single fact about the page.
  let previewing = $state(null);

  // The card the pointer is on, reported to the quilt so it dims the rest
  // (docs/adr/112). Deliberately not `previewing`: that one is set by BOTH
  // surfaces, so feeding it back to the canvas would mean a hovered tile
  // asked the canvas to focus the tile already under the pointer. This is
  // one-directional on purpose — the list points at the quilt, and the quilt
  // answers its own pointer itself.
  let hoveredCardId = $state(null);

  // A preview that came from the other surface dims every other card, the
  // way the quilt scrims every other tile (docs/adr/112): the lit card is
  // the one at full strength among faded ones, which reads from across the
  // screen where a thin coloured border did not. Only from the other
  // surface — a card hover sets both ids, and dimming the list under a
  // pointer that is reading it would fade the very rows it is about to
  // move to.
  let listDimmed = $derived(previewing !== null && hoveredCardId === null);

  // A preview never scrolls the list. Bringing the card to the reader moved
  // the list on every tile the pointer crossed on its way somewhere else;
  // the lit card among dimmed ones answers the hover without the motion.
  function preview(patch) {
    previewing = patch?.id ?? null;
  }

  // Opening a patch from this surface pushes its address; choosing another
  // one while a profile is already docked replaces it. The dock is the same
  // dock holding a different patch, and pushing each glance would make one
  // dismiss walk back through every patch the reader looked at.
  function openPatch(slug, source = null) {
    const path = source
      ? `/quilts/${remoteHost(source)}/patches/${slug}`
      : `/patches/${slug}`;
    if (dockedSlug) replaceRoute(path);
    else navigate(path);
  }

  // Tapping the surface behind a docked sheet dismisses it (docs/adr/078).
  // Only the sheet, and only where there is surface left to tap: in the
  // pane's slot the canvas stays live, so a pan that begins with a click
  // must not throw away what the reader is reading (docs/adr/094).
  function backgroundClick() {
    if (dockedSlug && dockForm === 'sheet') onDockClose();
  }

  function handleCanvasPatchClick(slug, source = null) {
    dockOrigin = null;
    openPatch(slug, source);
  }

  let resultCount = $derived(filtered.length);
</script>

<svelte:window bind:innerWidth={winW} />

<div class="social-home">
  <SocialHomeMobileHeader
    {dockedSlug}
    {dockForm}
    bind:mobileView
    {showMap}
    {mapEnabled}
    {quiltPath}
    {mapPath}
  />

  <!-- Main pane: quilt canvas or community map -->
  <div class="quilt-pane" data-canvas class:mobile-hidden={mobileView === 'list'}>
    {#if showMap}
      <!-- One voice per state: with the in-view lens on, the pane already
           says nothing is in view and offers the way back, so the map does
           not repeat it. With the lens off the pane lists everything and
           says nothing about the blank map, which is the case the map's own
           notice exists for (docs/adr/078). -->
      <MapView
        nodes={mapNodesFiltered}
        center={mapCenter}
        radius={mapRadius}
        insetRight={quiltInset}
        onMarkerClick={(node) => openPatch(node.slug, node._source || null)}
        onBackgroundClick={backgroundClick}
        announceOffscreen={!inViewActive}
        onPatchHover={(node) => hasPointer && preview(node)}
        hoveredId={previewing}
        onInViewChange={reportInView}
      />
    {:else}
      <QuiltCanvas
        filterTags={getSelectedTags()}
        searchQuery={getSearchQuery()}
        selectedPatchSlug={null}
        onPatchClick={handleCanvasPatchClick}
        myPatchRoles={roles}
        {quiltScope}
        insetRight={quiltInset}
        insetTop={quiltInsetTop}
        onClearFilter={resetFilters}
        onPatchHover={(patch) => hasPointer && preview(patch)}
        onBackgroundClick={backgroundClick}
        onInViewChange={reportInView}
        focusPatchId={hoveredCardId}
        onOpenSquareClick={() => navigate(OPEN_SQUARE_HREF)}
      />
    {/if}

  </div>

  <!-- Patch cards panel — or, with a pointer and a patch docked, the
       patch's profile in the list's place (docs/adr/094): the same slot,
       the same width, the list back the moment it is dismissed. The pill,
       the chips and the canvas around it are untouched, and the card the
       reader clicked grows into it. -->
  <div
    class="cards-pane"
    class:mobile-hidden={mobileView !== 'list'}
    class:pane-hidden={paneHidden}
    inert={paneHidden || null}
  >
    {#if dockedSlug && dockForm === 'panel'}
      <DockedProfile
        slug={dockedSlug}
        host={dockedHost}
        seed={dockedSeed}
        form="panel"
        origin={dockOrigin}
        onClose={onDockClose}
        onStanding={setStanding}
      />
    {:else}
      <SocialHomeCardsPanel
        {quiltScope}
        {routeName}
        {loading}
        {sorted}
        {ordered}
        {filtered}
        {resultCount}
        {lensAvailable}
        {inViewActive}
        {notFollowingAvailable}
        {notFollowingActive}
        {pressNotFollowing}
        {paneButtonLabel}
        {paneButtonPress}
        {listDimmed}
        {previewing}
        bind:hoveredCardId
        {hasPointer}
        {preview}
        {handlePatchCardClick}
        {showOpenCard}
        {setStanding}
      />
    {/if}
  </div>

  <!-- The show/hide control's canvas home (docs/adr/111, amended
       2026-09-20). With the list on screen the control ends the list's own
       header row, above. This copy stands in once the list is put away and
       there is no card to hold it: at the window's edge, on the canvas
       chrome layer with the view switcher. While a profile is docked there
       is no control at all — the pane is open for the profile, and the
       profile's dismiss is what ends that.

       The rail's toggle mirrored — same icon, same weights, flipped, because
       these are the two edges of one room and a reader who has learned the
       left one has learned this. -->
  {#if paneHidden}
    <button
      class="pane-toggle"
      onclick={paneButtonPress}
      title={paneButtonLabel}
      aria-label={paneButtonLabel}
      aria-pressed="false"
    >
      <SidebarSimple size={20} weight="duotone" />
    </button>
  {/if}

  <!-- The profile docked as a sheet (docs/adr/094): the patch a reader
       touched, shown over the surface they touched it from rather than a
       card about it. A sibling of the panes rather than a child of the
       quilt pane, which is its own stacking context at z-index 0 to keep
       Leaflet's ~1000s off the chrome — inside it, no z-index the sheet
       could carry would clear the floating buttons, and the filter button
       sat on the card's description (docs/adr/078's own correction). The
       panel form is not here: it lives in the cards pane above, whose slot
       it takes. -->
  {#if dockedSlug && dockForm === 'sheet'}
    <DockedProfile
      slug={dockedSlug}
      host={dockedHost}
      seed={dockedSeed}
      form={dockForm}
      onClose={onDockClose}
      onStanding={setStanding}
    />
  {/if}
</div>

<style>
  .social-home {
    position: relative;
    display: flex;
    height: 100vh;
    height: 100dvh; /* track the visible viewport so the panes fill the
                       screen without the page scrolling behind them.
                       Nothing positions against this box's bottom edge —
                       the floating chrome is fixed to the viewport (see
                       SocialHomeMobileHeader). */
    overflow: hidden;
  }

  /* ================================================================
     QUILT CANVAS — full-bleed behind everything; the quilt itself
     centers in the left portion via insetRight
     ================================================================ */
  .quilt-pane {
    position: absolute;
    inset: 0;
    min-width: 0;
    overflow: hidden;
    /* Own stacking context (z-index integer + positioned) so Leaflet's
       internal panes/controls — which carry z-index up to ~1000 — stay
       trapped below the chrome (bar 60, nav 55, pill 20) and the floating
       cards (10) instead of escaping to the root context. */
    z-index: 0;
  }

  /* ================================================================
     CARDS PANE — floats over the right side of the canvas; the pane
     itself is transparent, and the list inside it is one glass card
     (.cards-panel) the quilt pans behind
     ================================================================ */
  /* The width is the reader's, at three stops (docs/adr/111), published as
     one custom property so the shell's filter chips can clear the same edge
     the pane occupies. 45% used to be written here, in quiltInset, and again
     in SocialShell's chip offset — three literals agreeing by luck.
     The transition matches the sidebar rail's, and the canvas re-centres over
     the same duration so the quilt and this edge move together. */
  .cards-pane {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    width: var(--pw-cards-pane-w, 45%);
    display: flex;
    flex-direction: column;
    padding-top: 56px; /* clear the glass top bar */
    min-height: 0;
    z-index: 10;
    transition: width 150ms ease;
  }

  /* At the hidden stop the pane is zero-width and its contents are clipped
     rather than unmounted, so the width transition has something to carry
     out. Nothing inside can be reached or tabbed to on the way. */
  .cards-pane.pane-hidden {
    overflow: hidden;
    pointer-events: none;
  }

  /* The canvas copy: chrome on the same floating layer and with the same
     glass recipe as the view switcher, level with it on the opposite edge —
     the two ends of the canvas's top line. It only exists with the list put
     away, so it sits 12px off the window's edge like any floating chrome. */
  .pane-toggle {
    position: fixed;
    top: 68px;
    right: 12px;
    z-index: 20;
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    padding: 0;
    border: none;
    border-radius: 999px;
    background: var(--color-glass);
    backdrop-filter: blur(12px) saturate(1.2);
    -webkit-backdrop-filter: blur(12px) saturate(1.2);
    box-shadow: 0 2px 12px var(--color-shadow);
    color: var(--color-text-muted);
    cursor: pointer;
    transition: color 150ms ease;
  }

  /* The rail's icon points at a panel on the left; this one is the same room's
     right edge, so the glyph is mirrored rather than redrawn. Same icon, same
     two weights, so the pair reads as one idea seen from both sides. */
  .pane-toggle :global(svg) {
    transform: scaleX(-1);
  }

  .pane-toggle:hover {
    color: var(--color-text);
  }

  @media (prefers-reduced-motion: reduce) {
    .cards-pane,
    .pane-toggle {
      transition: none;
    }
  }

  /* ================================================================
     MOBILE — full-screen toggle, brand + tab switcher at top
     ================================================================ */
  @media (max-width: 768px) {
    .social-home {
      flex-direction: column;
      height: 100vh; /* full bleed — the quilt shows behind the chrome */
      height: 100dvh; /* dynamic viewport so the panes stop at the visible
                         bottom rather than under the browser's own bar */
    }

    /* Quilt pane: back in flow, full screen when active */
    .quilt-pane {
      position: relative;
      inset: auto;
      flex: 1;
      min-height: 0;
    }

    /* Cards pane: back in flow, full screen when active, opaque again.
       Top padding clears the fixed bar; the scroll area's bottom padding
       clears the bottom nav bar + the floating view toggle above it. */
    .cards-pane {
      position: relative;
      inset: auto;
      width: 100%;
      flex: 1;
      padding-top: 68px;
      background: var(--color-bg);
    }

    /* Show/hide is desktop-only (docs/adr/111) — below the breakpoint the
       panes toggle full-screen already, so there is nothing beside the
       canvas to hide and the pill in the mobile header is the control that
       answers this question. A pane hidden on a wide screen must not follow
       a reader to their phone and leave them with no list at all. */
    .pane-toggle {
      display: none;
    }

    /* Toggle visibility */
    .mobile-hidden {
      display: none !important;
    }
  }
</style>
