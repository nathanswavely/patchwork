<script>
  import { Heart, Wrench, UsersThree, FrameCorners, SidebarSimple, Plus } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { navigate, replaceRoute } from '../stores/router.svelte.js';
  import { scopedPath, surfaceForRoute } from '../lib/scope.js';
  import { canHover } from '../stores/viewport.svelte.js';
  import { hideCanvasZoom } from '../stores/canvasZoom.svelte.js';
  import { identityColorForPatch } from '../lib/quiltTheme.js';
  import { textMatches } from '../lib/textMatch.js';
  import { motifComponentForPatch } from '../lib/patchIcons.js';
  import { quiltOrder } from '../lib/quiltLayout.js';
  import { showsOpenSquare, OPEN_SQUARE_HREF } from '../lib/openSquare.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import { notFollowingYet } from '../lib/notFollowing.js';
  import { showToast } from '../stores/toast.svelte.js';
  import {
    getSelectedTags,
    getSearchQuery,
    getInstanceModules,
    getSubmissionsEnabled,
    resetFilters,
    getNotFollowingOnly,
    toggleNotFollowingOnly,
    getListOrder,
    setListOrder,
    getInViewOnly,
    setInViewOnly,
    toggleInViewOnly,
    isPaneHidden,
    setPaneHidden,
    togglePaneHidden,
    paneWidthCSS,
    paneFraction,
  } from '../stores/quilt.svelte.js';
  import {
    getRemoteFollows, findRemoteFollow,
    followRemotePatch, unfollowRemotePatch,
  } from '../stores/multiQuilt.svelte.js';
  import QuiltCanvas from '../components/QuiltCanvas.svelte';
  import MapView from '../components/MapView.svelte';
  import { placedLocationsOf } from '../lib/patchLocations.js';
  import PatchTile from '../components/PatchTile.svelte';
  import DockedProfile from '../components/DockedProfile.svelte';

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

  let mapNodesFiltered = $derived.by(() => {
    const tags = getSelectedTags();
    const query = getSearchQuery();
    let list = mapNodes;

    if (tags.length > 0) {
      list = list.filter(n => (n.tags || []).some(t => tags.includes(t)));
    }
    if (query.trim()) {
      list = list.filter(n =>
        textMatches(n.name, query) || textMatches(n.description, query)
      );
    }
    return list;
  });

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
        // Remote follows join the cards list from their stored snapshots,
        // marked by source; the canvas refreshes those snapshots on
        // successful live fetches.
        const remote = getRemoteFollows().map((f) => ({
          id: f.node_ap_id,
          slug: f.node_slug,
          name: f.node_name || f.node_slug,
          description: f.snapshot?.description || '',
          tags: f.snapshot?.tags || [],
          icon: f.snapshot?.icon || '',
          appearance: f.snapshot?.appearance || null,
          member_count: f.snapshot?.member_count || 0,
          event_count: f.snapshot?.event_count || 0,
          is_unclaimed: !!f.snapshot?.is_unclaimed,
          // Carried so a followed remote patch still reaches the map, which
          // now reads this same list rather than loading its own.
          latitude: f.snapshot?.latitude ?? null,
          longitude: f.snapshot?.longitude ?? null,
          _source: f.quilt_url,
        }));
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
  let narrowed = $derived.by(() => {
    let list = allPatches;
    const tags = getSelectedTags();
    const query = getSearchQuery();

    if (tags.length > 0) {
      list = list.filter(p => (p.tags || []).some(t => tags.includes(t)));
    }
    if (query.trim()) {
      list = list.filter(p =>
        textMatches(p.name, query) || textMatches(p.description, query)
      );
    }
    return list;
  });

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
    keptWhileNarrowed = new Set();
    toggleNotFollowingOnly();
  }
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

  function remoteHost(source) {
    return source.replace(/^https?:\/\//, '');
  }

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
  let busySlugs = $state(new Set());

  async function toggleFollow(e, patch) {
    e.stopPropagation();
    if (!isLoggedIn()) { navigate('/login'); return; }
    const slug = patch.slug;
    if (busySlugs.has(slug)) return;
    busySlugs = new Set(busySlugs).add(slug);
    const isFollowing = patch.viewer_standing === 'follower';
    try {
      if (isFollowing) {
        await api(`nodes/${slug}/leave`, { method: 'POST' });
        setStanding(slug, undefined);
        showToast(`Unfollowed ${patch.name}`, 'success');
      } else {
        await api(`nodes/${slug}/join`, { method: 'POST', body: { role: 'follower' } });
        setStanding(slug, 'follower');
        showToast(`Following ${patch.name}`, 'success');
      }
      // The rest of the app (the patch shell, the event form) still reads
      // the store.
      await loadMemberships();
    } catch (err) {
      showToast(err.message || 'Something went wrong', 'error');
    } finally {
      const next = new Set(busySlugs);
      next.delete(slug);
      busySlugs = next;
    }
  }

  function goManage(e, patch) {
    e.stopPropagation();
    navigate(`/patches/${patch.slug}/governance`);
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

  // Follow/unfollow a patch on another quilt — the row lives at home
  // (docs/adr/024), so this works from any browsed quilt.
  let busyRemote = $state(new Set());
  async function toggleRemoteFollow(e, patch) {
    e.stopPropagation();
    if (!isLoggedIn()) { navigate('/login'); return; }
    const key = `${patch._source}:${patch.slug}`;
    if (busyRemote.has(key)) return;
    busyRemote = new Set(busyRemote).add(key);
    try {
      const existing = findRemoteFollow(patch._source, patch.slug);
      if (existing) {
        await unfollowRemotePatch(existing.id);
        showToast(`Unfollowed ${patch.name}`, 'success');
      } else {
        await followRemotePatch({ quiltUrl: patch._source, node: patch });
        showToast(`Following ${patch.name}`, 'success');
      }
    } catch (err) {
      showToast(err.message || 'Something went wrong', 'error');
    } finally {
      const next = new Set(busyRemote);
      next.delete(key);
      busyRemote = next;
    }
  }

  let resultCount = $derived(filtered.length);
</script>

<!-- The card, in the one home it has (CONTEXT.md "Patch card"): the cards
     pane, which on a phone is the list view filling the screen. Its docked
     home retired with docs/adr/094 — a surface hands back the patch's own
     profile now, so a card standing alone at the foot of a canvas, naming
     the tap that would open the patch, has nothing left to be.
     A snippet rather than a component so the card keeps reaching this
     page's state directly instead of having eight callbacks threaded
     through it. -->
<!-- What the viewer is to this patch, and the one thing they can do about it
     from a card: admin → "Manage", member → "Member", anyone else → the
     follow heart. A labelled chip in the tile's corner — labelled because
     the ladder these three name (follower → member → admin) is the pattern
     a reader is here to learn, and an unlabelled wrench teaches nobody
     what an admin is. -->
{#snippet relationship(patch)}
  {#if patch._source}
    {@const remoteFollowing = !!findRemoteFollow(patch._source, patch.slug)}
    <button
      class="card-corner card-follow-btn"
      class:following={remoteFollowing}
      onclick={(e) => toggleRemoteFollow(e, patch)}
      disabled={busyRemote.has(`${patch._source}:${patch.slug}`)}
      title={remoteFollowing ? 'Unfollow' : 'Follow'}
      aria-pressed={remoteFollowing}
    >
      <Heart size={14} weight={remoteFollowing ? 'fill' : 'duotone'} />
      <span>{remoteFollowing ? 'Following' : 'Follow'}</span>
    </button>
  {:else if patch.viewer_standing === 'admin'}
    <button class="card-corner card-manage-chip" onclick={(e) => goManage(e, patch)} title="You manage this patch">
      <Wrench size={14} weight="duotone" />
      <span>Manage</span>
    </button>
  {:else if patch.viewer_standing === 'member'}
    <span class="card-corner card-member-chip" title="You're a member of this patch">
      <UsersThree size={14} weight="duotone" />
      <span>Member</span>
    </span>
  {:else if patch.viewer_standing === 'pending'}
    <span class="card-corner card-requested-chip" title="Your membership request is waiting on this patch's admins">
      <UsersThree size={14} weight="duotone" />
      <span>Requested</span>
    </span>
  {:else}
    {@const following = patch.viewer_standing === 'follower'}
    <button
      class="card-corner card-follow-btn"
      class:following
      onclick={(e) => toggleFollow(e, patch)}
      disabled={busySlugs.has(patch.slug)}
      title={following ? 'Unfollow' : 'Follow'}
      aria-pressed={following}
    >
      <Heart size={14} weight={following ? 'fill' : 'duotone'} />
      <span>{following ? 'Following' : 'Follow'}</span>
    </button>
  {/if}
{/snippet}

{#snippet patchCard(patch)}
          {@const Motif = motifComponentForPatch(patch)}
          <div
            class="patch-card"
            class:previewing={previewing === patch.id}
            data-patch-id={patch.id}
            onclick={() => handlePatchCardClick(patch)}
            onmouseenter={() => { if (hasPointer) { preview(patch); hoveredCardId = patch.id; } }}
            onmouseleave={() => { if (hasPointer) { preview(null); hoveredCardId = null; } }}
            role="button"
            tabindex="0"
          >
            <div class="card-image" style="background: {identityColorForPatch(patch)}">
              <PatchTile {patch} />
              <!-- The patch's state in a word, where the quilt's name badge
                   says it with a dashed outline (CONTEXT.md "Unclaimed
                   outline"). The right corner is the role/follow chip's. -->
              {#if patch.is_unclaimed}
                <span class="card-unclaimed-chip">Unclaimed</span>
              {/if}
              {#if patch._source}
                <span class="card-source-chip" title="On {remoteHost(patch._source)}">
                  {remoteHost(patch._source)}
                </span>
              {/if}
              {@render relationship(patch)}
            </div>
            <div class="card-body">
              <h3 class="card-title">
                <span class="card-motif" style="background: {identityColorForPatch(patch)}" aria-hidden="true">
                  <Motif size={12} weight="fill" color="#fff" />
                </span>
                {patch.name}
              </h3>
              <!-- A card says what is coming up, the figure the profile it
                   opens states. A remote patch comes from a cross-quilt
                   snapshot that carries only the all-time event_count, so
                   it keeps the plain word "events": the two are never
                   labelled with each other's word (CONTEXT.md
                   "Upcoming events"). -->
              <p class="card-stats">{patch.is_unclaimed ? `${patch.follower_count || 0} follower${patch.follower_count === 1 ? '' : 's'}` : `${patch.member_count || 0} member${patch.member_count === 1 ? '' : 's'}`}{' · '}{#if patch.upcoming_event_count !== undefined}{patch.upcoming_event_count} upcoming event{patch.upcoming_event_count === 1 ? '' : 's'}{:else}{patch.event_count || 0} event{patch.event_count === 1 ? '' : 's'}{/if}</p>
              <!-- The patch's tags in its admins' order (docs/adr/021), as
                   many whole ones as fit on one line: the row wraps and is
                   one line tall, so a tag that would not fit drops out with
                   its separator rather than being cut mid-word. Plain text,
                   not chips: the card is one tap target, and filtering is
                   the profile's to offer. Approved tags only — the tree
                   never sends a suggested one (docs/adr/114). -->
              {#if patch.tags?.length}
                <p class="card-tags">{#each patch.tags as tag (tag)}<span class="card-tag">{tag}</span>{/each}</p>
              {/if}
              {#if patch.description}
                <p class="card-desc">{patch.description}</p>
              {/if}
              <!-- Declared by the patch's admins
                   (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
                   decision 6). The card wears it; the quilt tile does not. -->
              {#if patch.ai_work === true}
                <p class="card-ai">
                  <span class="lt-pill" title="This patch's admins say its work relies heavily on AI.">AI work</span>
                </p>
              {/if}
            </div>
          </div>
{/snippet}

<svelte:window bind:innerWidth={winW} />

<div class="social-home">
  <!-- Mobile header: view toggle floating below the global bar (the bar
       already carries the scope switcher on mobile) -->
  <!-- One temporary overlay at a time: the view pill steps aside while a
       card is docked over the same corner of the screen. -->
  <div class="mobile-header" class:hidden={!!dockedSlug && dockForm === 'sheet'}>
    <div class="mobile-pill-toggle">
      <button class="pill-option" class:active={mobileView === 'main' && !showMap} onclick={() => { if (showMap) navigate(quiltPath); mobileView = 'main'; }}>Quilt</button>
      {#if mapEnabled}
        <button class="pill-option" class:active={mobileView === 'main' && showMap} onclick={() => { if (!showMap) navigate(mapPath); mobileView = 'main'; }}>Map</button>
      {/if}
      <button class="pill-option" class:active={mobileView === 'list'} onclick={() => mobileView = 'list'}>List</button>
    </div>
  </div>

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
    <!-- One glass card for the whole list: the header and the scrolling
         cards share a single surface with the docked profile's margins, so
         the quilt shows through one calm pane rather than around every card.
         The header used to be its own floating card over loose cards, and
         at desktop width the quilt behind, the header edge and forty card
         edges all competed. -->
    <div class="cards-panel pw-canvas-card">
    <!-- The list's header carries only the list's own controls
         (docs/adr/074). The Quilt/Map switch used to sit here and now lives
         on the canvas, which is the thing it changes. -->
    <div class="cards-header">
      <h2>Patches</h2>
      <span class="cards-count">
        {#if inViewActive}{resultCount} of {ordered.length} in view{:else}{resultCount} results{/if}
      </span>
      <div class="list-controls">
        {#if lensAvailable}
          <button
            class="list-control"
            class:active={getInViewOnly()}
            aria-pressed={getInViewOnly()}
            onclick={toggleInViewOnly}
            title={getInViewOnly()
              ? 'Showing only the patches in view. Click to show the whole quilt.'
              : 'Show only the patches in view'}
          >
            <FrameCorners size={14} weight="bold" />
            In view
          </button>
        {/if}
        {#if notFollowingAvailable}
          <button
            class="list-control"
            class:active={getNotFollowingOnly()}
            aria-pressed={getNotFollowingOnly()}
            onclick={pressNotFollowing}
            title={getNotFollowingOnly()
              ? 'Hiding the patches you follow, belong to or run. Click to show every patch.'
              : 'Hide the patches you already follow, belong to or run'}
          >
            Not following yet
          </button>
        {/if}
        <select
          class="list-order"
          aria-label="Order patches"
          value={getListOrder()}
          onchange={(e) => setListOrder(e.currentTarget.value)}
        >
          <option value="quilt">Quilt order</option>
          <option value="recent">Recently added</option>
          <option value="alpha">A→Z</option>
        </select>
      </div>
      <!-- The show/hide control (docs/adr/111, amended 2026-09-20): at the
           end of the card's own header row while the list is there, on the
           edge it puts the card away toward. Hidden, the card is gone with
           it, so the canvas copy below takes over at the window's edge. -->
      <button
        class="pane-toggle in-card"
        onclick={paneButtonPress}
        title={paneButtonLabel}
        aria-label={paneButtonLabel}
        aria-pressed="true"
      >
        <SidebarSimple size={20} weight="fill" />
      </button>
    </div>

    <div class="cards-scroll lt-scroll-thin">
      {#if loading}
        <div class="cards-loading">
          {#each Array(6) as _}
            <div class="card-skeleton">
              <div class="skel-image"></div>
              <div class="skel-text"></div>
              <div class="skel-text short"></div>
            </div>
          {/each}
        </div>
      {:else if filtered.length === 0}
        <div class="cards-empty">
          {#if notFollowingActive && sorted.length > 0 && ordered.length === 0}
            <!-- The lens that hides what the reader holds left nothing:
                 every patch that matches is already theirs. Named, with the
                 one step back, like every lens that empties the list
                 (docs/adr/033). -->
            <p class="lt-muted">
              You already follow every patch{getSelectedTags().length > 0 || getSearchQuery().trim() ? ' that matches your filter' : ' here'}.
            </p>
            <div class="empty-actions">
              <button class="lt-btn lt-btn-secondary" onclick={pressNotFollowing}>Show them all</button>
            </div>
          {:else if inViewActive && ordered.length > 0}
            <!-- The lens narrowed to nothing while the quilt still holds
                 patches: say how many, and offer the one step back. -->
            <p class="lt-muted">
              No patches in view. {ordered.length} elsewhere on the quilt.
            </p>
            <div class="empty-actions">
              <button class="lt-btn lt-btn-secondary" onclick={() => setInViewOnly(false)}>Show them all</button>
            </div>
          {:else if getSelectedTags().length > 0 || getSearchQuery().trim()}
            <!-- Name the active lenses (docs/adr/033): composed narrowing
                 must explain itself where it produces nothing. -->
            <p class="lt-muted">
              No patches match your filter{quiltScope === 'my' ? ' in My Quilt' : ''}.
            </p>
            <div class="empty-actions">
              <button class="lt-btn lt-btn-secondary" onclick={resetFilters}>Clear filter</button>
              {#if quiltScope === 'my'}
                <button class="lt-btn lt-btn-secondary" onclick={() => navigate(scopedPath(surfaceForRoute(routeName) || 'quilt', 'local'))}>Search the whole quilt</button>
              {/if}
              {#if getSearchQuery().trim() && getSubmissionsEnabled()}
                <button class="lt-btn lt-btn-secondary" onclick={() => navigate(`/submit?name=${encodeURIComponent(getSearchQuery().trim())}`)}>Suggest a patch</button>
              {/if}
            </div>
          {:else if quiltScope === 'my'}
            <!-- An empty My Quilt (docs/adr/2026-12-04-a-signed-in-person-
                 starts-on-their-own-quilt.md): someone who has followed
                 nothing yet, so the list names the two ways out. -->
            <p class="lt-muted">Patches you follow and join are listed here.</p>
            <div class="empty-actions">
              <button class="lt-btn lt-btn-primary" onclick={() => navigate(OPEN_SQUARE_HREF)}>Find patches</button>
              <button class="lt-btn lt-btn-secondary" onclick={() => navigate(scopedPath(surfaceForRoute(routeName) || 'quilt', 'local'))}>Browse the whole quilt</button>
            </div>
          {:else}
            <p class="lt-muted">No patches here yet.</p>
            {#if getSubmissionsEnabled()}
              <a href="/submit" class="suggest-link" onclick={(e) => { e.preventDefault(); navigate('/submit'); }}>Know a group that belongs here? Suggest a patch</a>
            {/if}
          {/if}
        </div>
      {:else}
        <div class="cards-grid" class:dimmed={listDimmed}>
          {#each filtered as patch (patch.id)}
            {@render patchCard(patch)}
          {/each}
          {#if showOpenCard}
            <a
              class="patch-card open-card"
              href={OPEN_SQUARE_HREF}
              onclick={(e) => { e.preventDefault(); navigate(OPEN_SQUARE_HREF); }}
            >
              <div class="card-image open-card-image" aria-hidden="true">
                <Plus size={24} weight="bold" />
              </div>
              <div class="card-body">
                <h3 class="card-title">Find more patches</h3>
                <p class="card-stats">Your quilt fills in as you follow and join.</p>
              </div>
            </a>
          {/if}
        </div>
        {#if getSubmissionsEnabled()}
          <div class="cards-footer">
            <a href="/submit" class="suggest-link" onclick={(e) => { e.preventDefault(); navigate('/submit'); }}>Know a group that's missing? Suggest a patch</a>
          </div>
        {/if}
      {/if}
    </div>
    </div>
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
                       .mobile-header below). */
    overflow: hidden;
  }

  /* ================================================================
     MOBILE HEADER — hidden on desktop/tablet, shown on mobile
     ================================================================ */
  .mobile-header {
    display: none;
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

  /* The list is one card, full height. The same margins, edge and shadow as
     the docked profile that takes this slot (DockedProfile's .dock.panel),
     so the two things that can occupy the pane are the same shape. The
     backdrop is the rail panel's recipe, not --color-glass: at 0.92 alpha a
     card this size is a wall, and the point of a card over the quilt is
     that the quilt is still there behind it. Blur keeps the tiles' colour
     and drops their labels, so nothing behind competes with the list. */
  .cards-panel {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    /* No top margin: the pane's own padding already ends at 56px, which is
       where the rail's card starts on the other side (SocialShell's
       .sidebar-rail.quilt-mode). The bar paints no edge on this route, so
       the two cards hang from the same line with nothing between. */
    margin: 0 16px 16px;
    /* Its glass is .pw-canvas-card (app.css), shared with the filter
       chips' open card. The corners clip the scroll area, so the cards
       slide under the header's edge rather than past the panel's rounded
       corners. */
    overflow: hidden;
  }

  /* The header has to survive the one-column stop (docs/adr/111), where it
     has roughly half the width it was drawn at. It wraps onto a second row
     rather than squeezing: unwrapped, the count broke mid-phrase ("37 /
     results"), "In view" broke across two lines, and the width control
     itself was pushed off the end — a control that cannot be reached at one
     of its own stops. `margin-left: auto` on the group keeps it right-
     aligned on whichever row it lands on.

     A row of the panel, not a card of its own: one edge below it separates
     it from the scrolling cards. The show/hide control ends the row, on the
     edge it puts the card away toward, so the right padding is the button's
     own breathing room rather than the text's. */
  .cards-header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    row-gap: 6px;
    gap: 8px;
    padding: 8px 8px 8px 14px;
    border-bottom: 1px solid var(--color-border);
    flex-shrink: 0;
  }

  /* In the card: the bar's sidebar toggle, mirrored — no chip, no glass, a
     hover wash on the surface it already sits on. Centred on the row rather
     than on the text baseline, which an icon has none of. */
  .pane-toggle.in-card {
    position: static;
    align-self: center;
    width: 32px;
    height: 32px;
    border-radius: var(--radius);
    background: none;
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
    box-shadow: none;
    color: var(--color-text-muted);
  }

  .pane-toggle.in-card:hover {
    background: var(--color-overlay);
    color: var(--color-text);
  }

  .cards-header h2 {
    font-size: 1.1rem;
    font-weight: 700;
  }

  .cards-count {
    font-size: 0.8rem;
    color: var(--color-text-muted);
    white-space: nowrap;
  }

  /* The list's own controls (docs/adr/074) — both change the list, so both
     live on it. */
  .list-controls {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .list-control,
  .list-order {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    border: 1px solid var(--color-border);
    border-radius: 999px;
    background-color: transparent;
    font-family: inherit;
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--color-text-muted);
    white-space: nowrap;
    cursor: pointer;
    transition: background 150ms ease, color 150ms ease, border-color 150ms ease;
  }

  .list-control {
    padding: 4px 10px;
  }

  /* The select takes its padding through Liquid Textile's tokens, which
     also place its chevron; padding here would put the text under it.
     The min-width fits "Recently added": Chromium's styled select is as
     wide as the choice showing, so without it the chip went from 64px to
     131px between orders and moved "In view" each time. */
  .list-order {
    --lt-field-pad-y: 4px;
    --lt-field-pad-x: 10px;
    min-width: 11em;
  }

  .list-control:hover,
  .list-order:hover {
    color: var(--color-text);
    border-color: var(--color-primary);
  }

  /* Where the browser draws the option list itself, it does not inherit
     this control's transparent background: the popup lands on the UA's own
     surface while the options keep our muted text, which in dark mode is
     pale-on-pale. Every other select in the app sits on --color-surface and
     never had the problem; this one absorbs into the toolbar, so its popup
     has to be given the colours the control gave up. Where Liquid Textile
     draws the list (base-select, fine pointer), it sets these already, and
     this rule would paint over its hover rows. */
  @supports not (appearance: base-select) {
    .list-order option {
      background: var(--color-surface);
      color: var(--color-text);
    }
  }
  @media (pointer: coarse) {
    .list-order option {
      background: var(--color-surface);
      color: var(--color-text);
    }
  }

  .list-control.active {
    background: var(--color-primary);
    border-color: var(--color-primary);
    color: var(--color-btn-on-primary);
  }


  .cards-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 12px 14px;
  }

  /* ================================================================
     PATCH CARDS
     ================================================================ */
  .mobile-header.hidden {
    display: none;
  }

  .cards-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 12px;
  }

  .patch-card {
    display: flex;
    flex-direction: column;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    overflow: hidden;
    cursor: pointer;
    background: var(--color-surface);
    text-align: left;
    box-shadow: 0 2px 10px var(--color-shadow);
    transition: box-shadow 150ms ease, border-color 150ms ease, opacity 150ms ease;
    padding: 0;
  }

  /* The previewed card, whether the pointer is on it or on its tile. Lift
     only — nothing that changes the card's size, or the list would reflow
     under a pointer that is merely passing over the quilt. The emphasis is
     what happens to the *other* cards, below. */
  .patch-card.previewing {
    box-shadow: 0 4px 16px var(--color-shadow);
  }

  /* Pointed at from the quilt or the map, every other card fades — the
     list's own version of the quilt's hover dim (docs/adr/112), and the
     same strength: the quilt's scrim is 62% of the background, so the card
     keeps 38%. Opacity rather than a scrim because the cards are opaque
     surfaces over glass, and fading one toward the glass is what a scrim of
     the panel's own colour would do anyway. The transition is the whole
     smoothing: crossing tile to tile keeps the list dimmed and moves the lit
     card, and the 150ms swallows the empty instant between one tile's leave
     and the next one's enter. */
  .cards-grid.dimmed .patch-card:not(.previewing) {
    opacity: 0.38;
  }

  .patch-card:hover {
    border-color: var(--color-primary);
    box-shadow: 0 4px 16px var(--color-shadow);
  }

  /* The open square's card: unsewn, like the square on the quilt — no
     fabric, a basting line, and the same tokens so it holds in both themes. */
  .open-card {
    color: inherit;
    text-decoration: none;
    border-style: dashed;
    box-shadow: none;
  }
  .open-card-image {
    color: var(--color-text-muted);
    background: color-mix(in srgb, var(--color-surface) 60%, var(--color-bg));
    transition: color 150ms ease;
  }
  .open-card:hover .open-card-image,
  .open-card:focus-visible .open-card-image {
    color: var(--color-primary);
  }

  .card-image {
    height: 100px;
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .card-corner {
    position: absolute;
    top: 8px;
    right: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    border: none;
    background: var(--color-glass);
    color: var(--color-text);
  }

  /* Unclaimed chip: the word itself, in the source chip's glass, so a card
     says a patch's state where a phone can read it. */
  .card-unclaimed-chip {
    position: absolute;
    top: 8px;
    left: 8px;
    background: var(--color-glass);
    color: var(--color-text);
    font-size: 0.68rem;
    font-weight: 700;
    padding: 2px 8px;
    border-radius: 999px;
  }

  /* Source chip: which quilt a remote patch lives on (docs/adr/024). */
  .card-source-chip {
    position: absolute;
    bottom: 8px;
    left: 8px;
    background: var(--color-glass);
    color: var(--color-text);
    font-size: 0.68rem;
    font-weight: 700;
    padding: 2px 8px;
    border-radius: 999px;
    max-width: 70%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .card-manage-chip,
  .card-member-chip,
  .card-requested-chip,
  .card-follow-btn {
    gap: 4px;
    padding: 5px 10px;
    border-radius: 999px;
    font-size: 0.7rem;
    font-weight: 700;
    font-family: inherit;
  }

  .card-manage-chip,
  .card-follow-btn {
    cursor: pointer;
    transition: color 150ms ease;
  }

  .card-manage-chip:hover {
    color: var(--color-primary);
  }

  .card-follow-btn:hover,
  .card-follow-btn.following {
    color: var(--color-error);
  }

  .card-follow-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .card-body {
    padding: 10px 12px;
  }

  .card-motif {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    flex-shrink: 0;
    vertical-align: -4px;
    margin-right: 4px;
  }

  .card-title {
    font-size: 0.9rem;
    font-weight: 700;
    color: var(--color-text);
    margin-bottom: 2px;
  }

  .card-stats {
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--color-text);
    margin-bottom: 4px;
  }

  .card-ai {
    margin-top: 0.3rem;
  }

  .card-tags {
    display: flex;
    flex-wrap: wrap;
    overflow: hidden;
    height: 1.4em;
    line-height: 1.4;
    font-size: 0.72rem;
    color: var(--color-text-muted);
    margin-bottom: 4px;
  }

  .card-tag {
    white-space: nowrap;
  }

  /* The separator belongs to the tag after it, so a tag that wraps out of
     sight takes its dot with it and the line never ends on one. */
  .card-tag + .card-tag::before {
    content: '·';
    padding: 0 0.35em;
  }

  /* A first tag longer than the card is the one case that cannot drop out. */
  .card-tag:first-child {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .card-desc {
    font-size: 0.75rem;
    color: var(--color-text-muted);
    line-height: 1.4;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  /* A request nobody has answered: stated, not offered. Muted and italic
     so it reads as a state beside the chips that report standing. */
  .card-requested-chip {
    color: var(--color-text-muted);
    font-style: italic;
  }

  /* Skeletons */
  .cards-loading {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 12px;
  }

  .card-skeleton {
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    overflow: hidden;
    background: var(--color-surface);
  }

  .skel-image {
    height: 100px;
    background: var(--color-overlay);
  }

  .skel-text {
    height: 14px;
    margin: 10px 12px 0;
    background: var(--color-overlay);
    border-radius: 4px;
  }

  .skel-text.short {
    width: 60%;
    margin-bottom: 10px;
  }

  /* Plain text in the panel. It was a glass card of its own when the
     cards floated loose over the quilt; inside a card it would be a card
     in a card. */
  .cards-empty {
    text-align: center;
    padding: 1.25rem;
  }

  .cards-empty .suggest-link {
    display: inline-block;
    margin-top: 0.5rem;
  }

  .empty-actions {
    display: flex;
    justify-content: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 0.75rem;
  }

  .cards-footer {
    text-align: center;
    padding: 1rem 0 0.5rem;
  }

  .suggest-link {
    font-size: 0.8rem;
    font-weight: 600;
    color: var(--color-text-muted);
    text-decoration: none;
  }

  .suggest-link:hover {
    color: var(--color-primary);
  }

  /* ================================================================
     TABLET — side-by-side, 1-col cards
     ================================================================ */
  @media (max-width: 1024px) {
    .cards-grid {
      grid-template-columns: 1fr;
    }

    .cards-loading {
      grid-template-columns: 1fr;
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

    /* View toggle floats just above the bottom nav bar, in thumb reach.
       pointer-events pass through around the pill so the canvas stays
       pannable.

       FIXED, not absolute, and sharing --pw-canvas-chrome-bottom with the
       info and filter buttons in SocialShell: the three are one floating
       row and must measure from the same box. Absolute inside the 100dvh
       .social-home agreed with those fixed buttons in a narrowed desktop
       window and sat about a safe-area's height above them on an iPhone,
       where the box a fixed element resolves against and the one 100dvh
       sizes are not reliably the same. Same offset was never enough. */
    .mobile-header {
      display: flex;
      justify-content: center;
      position: fixed;
      bottom: var(--pw-canvas-chrome-bottom);
      left: 0;
      right: 0;
      padding: 0 16px;
      z-index: 20;
      pointer-events: none;
    }

    /* 4px padding + a 28px option = 36px, the height of the info and
       filter buttons it sits between. Pinned rather than left to the
       button's default line box, so the row stays level. */
    .mobile-pill-toggle {
      display: flex;
      align-items: center;
      height: 36px;
      box-sizing: border-box;
      pointer-events: auto;
      background: var(--color-glass);
      backdrop-filter: blur(16px);
      -webkit-backdrop-filter: blur(16px);
      border-radius: 999px;
      padding: 4px;
      box-shadow: 0 2px 12px var(--color-shadow);
    }

    .pill-option {
      display: flex;
      align-items: center;
      height: 28px;
      padding: 0 16px;
      border: none;
      background: none;
      border-radius: 999px;
      font-size: 0.82rem;
      font-weight: 600;
      color: var(--color-text-muted);
      cursor: pointer;
      transition: background 150ms ease, color 150ms ease;
    }

    .pill-option.active {
      background: var(--color-surface);
      color: var(--color-text);
      box-shadow: 0 1px 3px var(--color-shadow);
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

    .cards-scroll {
      padding: 12px 16px calc(124px + env(safe-area-inset-bottom, 0px));
    }

    /* The list's header stays on a phone: the order is the list's own
       control and the count is how a filter reports what it did, and with
       the header hidden a phone had neither. It lines up with the cards
       below it, and the select takes a thumb's height. The in-view lens
       and the show/hide control are absent by their own rules. */
    .cards-header {
      align-items: center;
      padding: 4px 16px 8px;
      border-bottom: none;
    }

    .list-order {
      --lt-field-pad-y: 8px;
      --lt-field-pad-x: 12px;
      font-size: 0.8rem;
    }

    /* The list fills the screen here and the pane is opaque already, so
       the card dissolves: no edge, no inset, nothing to see through. */
    .cards-panel {
      margin: 0;
      border: none;
      border-radius: 0;
      background: none;
      backdrop-filter: none;
      -webkit-backdrop-filter: none;
      box-shadow: none;
    }

    /* Toggle visibility */
    .mobile-hidden {
      display: none !important;
    }
  }
</style>
