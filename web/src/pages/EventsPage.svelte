<script>
  import { untrack } from 'svelte';
  import { CalendarBlank, CaretDown } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { navigate, getQuery, replaceRoute } from '../stores/router.svelte.js';
  import {
    getSelectedTags,
    setSelectedTags,
    getSearchQuery,
    setSearchQuery,
    resetFilters,
    getAllTags,
    areTagsLoaded,
  } from '../stores/quilt.svelte.js';
  import { scopedPath } from '../lib/scope.js';
  import { parseEventsQuery, eventsQueryString, hasEventsParams } from '../lib/eventsUrl.js';
  import FilterChips from '../components/FilterChips.svelte';
  import EventTierChip from '../components/EventTierChip.svelte';
  import MadeWithAI from '../components/MadeWithAI.svelte';
  import SubscribeFeeds from '../components/SubscribeFeeds.svelte';
  import { listAiValue } from '../lib/aiUse.js';
  import EventRowFacts from '../components/EventRowFacts.svelte';
  import { getRemoteFollows } from '../stores/multiQuilt.svelte.js';
  import { sortByDate } from '../lib/multiQuilt.js';
  import { textMatches } from '../lib/textMatch.js';
  import {
    formatEventDate as formatDate,
    formatEventTime as formatTime,
    eventDateRange,
  } from '../lib/datetime.js';

  let { quiltScope = 'local' } = $props();

  let allEvents = $state([]);
  let loading = $state(true);
  let listCursor = $state('');
  let hasMore = $state(false);
  let patchMap = $state(new Map());
  // Which scope patchMap was built for. A plain variable, deliberately not
  // $state: it is read inside loadData, which runs from an $effect, and a
  // reactive read of something that same effect writes is what made this page
  // fetch its list three times per view.
  let patchMapScope = null;

  // Date filter state
  let dateFilterOpen = $state(false);
  let datePreset = $state('any'); // 'any','today','tomorrow','weekend','week','nextweek','month','custom'
  let customFrom = $state('');
  let customTo = $state('');
  // What the custom picker's inputs hold until Apply. Bound straight to
  // customFrom/customTo, every keystroke in a date field moved the range,
  // refetched the list and rewrote the URL before anyone pressed Apply.
  let draftFrom = $state('');
  let draftTo = $state('');
  let showCustomPicker = $state(false);

  // The view travels in the URL (#507, lib/eventsUrl.js). A link that names
  // any of it is the whole view: what it leaves out is off, so the sender
  // and the reader see the same list. A bare /events (the nav link) keeps the
  // standing filter instead, which survives navigation (docs/adr/033).
  {
    const query = getQuery();
    if (hasEventsParams(query)) {
      const view = parseEventsQuery(query);
      datePreset = view.datePreset;
      customFrom = view.customFrom;
      customTo = view.customTo;
      setSelectedTags(view.tags);
      setSearchQuery(view.q);
    }
  }

  // A tag the vocabulary does not have (renamed, retired, or typed into a
  // link) draws no chip, so it could be neither seen nor cleared, and it
  // matched nothing. Dropped once the vocabulary is known.
  $effect(() => {
    // An empty vocabulary is also what a failed fetch leaves, so it erases
    // nothing.
    if (!areTagsLoaded() || getAllTags().length === 0) return;
    const known = new Set(getAllTags());
    const tags = getSelectedTags();
    if (tags.some((t) => !known.has(t))) {
      untrack(() => setSelectedTags(tags.filter((t) => known.has(t))));
    }
  });

  // Written with replaceState, never a history entry per click: Back leaves
  // the page rather than stepping through every filter tried on it. The path
  // comes from the scope prop rather than the router, so it re-runs when the
  // scope switcher moves to /events/my (which drops the query) and never
  // writes this page's query onto a page being navigated to.
  $effect(() => {
    const qs = eventsQueryString({
      datePreset,
      customFrom,
      customTo,
      tags: getSelectedTags(),
      q: getSearchQuery(),
    });
    const path = scopedPath('events', quiltScope);
    const want = qs ? `${path}?${qs}` : path;
    untrack(() => {
      if (window.location.pathname !== path) return;
      if (window.location.pathname + window.location.search !== want) replaceRoute(want);
    });
  });

  // The bounds are instants, not bare dates — see eventDateRange. They also
  // travel to other quilts on the My Quilt path below, where a date string
  // would have meant that reader's day rather than this one's.
  let dateRange = $derived(eventDateRange(datePreset, { customFrom, customTo }));

  let dateLabel = $derived.by(() => {
    if (datePreset === 'any') return 'Any date';
    if (datePreset === 'today') return 'Today';
    if (datePreset === 'tomorrow') return 'Tomorrow';
    if (datePreset === 'weekend') return 'This weekend';
    if (datePreset === 'week') return 'This week';
    if (datePreset === 'nextweek') return 'Next week';
    if (datePreset === 'month') return 'This month';
    if (datePreset === 'custom') {
      if (customFrom && customTo) return `${customFrom} – ${customTo}`;
      if (customFrom) return `From ${customFrom}`;
      return 'Custom range';
    }
    return 'Any date';
  });

  // Neither of these loads anything itself: the range is a dependency of
  // the load effect below, and calling loadData here as well fetched the
  // list twice per pick.
  function selectPreset(preset) {
    datePreset = preset;
    showCustomPicker = false;
    dateFilterOpen = false;
  }

  function openCustomPicker() {
    draftFrom = customFrom;
    draftTo = customTo;
    showCustomPicker = true;
  }

  function applyCustomRange() {
    // Typed backwards, the range is put the right way round rather than
    // asking the server for a window that ends before it starts.
    const [f, t] = draftTo && draftTo < draftFrom ? [draftTo, draftFrom] : [draftFrom, draftTo];
    customFrom = f;
    customTo = t;
    datePreset = 'custom';
    showCustomPicker = false;
    dateFilterOpen = false;
  }

  function handleWindowClick(e) {
    if (dateFilterOpen && !e.target.closest('.date-filter')) {
      dateFilterOpen = false;
      showCustomPicker = false;
    }
  }

  // The tag and search filter runs here in the browser, through each
  // event's patch, so it can only find rows that have been loaded. While it
  // is on, the list is every page for the range rather than the first one:
  // a filter over page one found only page one's matches, and said "No
  // events match" when the next page had them.
  let filterActive = $derived(getSelectedTags().length > 0 || !!getSearchQuery().trim());

  $effect(() => {
    void quiltScope;
    void dateRange;
    void filterActive;
    // Remote follows are a dependency only where they are an ingredient: on
    // My Quilt, where they merge into the feed below. The whole-quilt list
    // has nothing to do with them, and tracking them there re-ran this
    // effect — and refetched the whole list — the moment the store resolved.
    if (quiltScope === 'my') void getRemoteFollows().length;
    untrack(loadData);
  });

  // A load superseded by a newer one (the range or the filter changed while
  // it was in flight) drops its answer rather than overwrite the newer list.
  let loadSeq = 0;

  async function loadData() {
    const seq = ++loadSeq;
    loading = true;
    try {
      const { from, to } = dateRange;
      // `params` is the shared half of the query and travels to OTHER quilts
      // below; the scope suffix is this quilt's alone. A remote quilt has no
      // idea who is asking (CORS is `*`, so no cookie ever rides along), and
      // would answer scope=my with an empty list — the follows are what scope
      // a remote quilt's events, not this parameter.
      let params = `?from=${encodeURIComponent(from)}&limit=50`;
      if (to) params += `&to=${encodeURIComponent(to)}`;
      const localParams = params + (quiltScope === 'my' ? '&scope=my' : '');

      if (patchMapScope !== quiltScope) {
        // The tag/search filter resolves an event to its patch through this
        // map, so it has to be drawn at the same scope as the list — on My
        // Quilt that includes private patches you belong to, which the
        // unscoped tree does not list at all. Fetched with the whole tree
        // rather than the public one, filtering silently dropped them.
        const treeResp = await api(`nodes/tree${quiltScope === 'my' ? '?scope=my' : ''}`);
        const tree = treeResp.tree || treeResp;
        const map = new Map();
        for (const child of (tree.children || [])) {
          map.set(child.id, child);
        }
        patchMap = map;
        patchMapScope = quiltScope;
      }

      let events;
      let cursor = '';
      if (filterActive) {
        const query = { from };
        if (to) query.to = to;
        if (quiltScope === 'my') query.scope = 'my';
        events = await allPages('events', query);
      } else {
        const data = await api(`events${localParams}`);
        events = data.items || [];
        cursor = data.next_cursor || '';
      }
      if (seq !== loadSeq) return;
      listCursor = cursor;
      hasMore = !!cursor;
      // Only a filter reads the map, so only a filter pays for the lookups.
      if (quiltScope === 'my' && filterActive) await addMarkedPatches(events);
      if (seq !== loadSeq) return;

      // My Quilt merges events from remote followed patches, date-sorted,
      // each carrying its source quilt (docs/adr/024). Unreachable quilts
      // simply contribute nothing.
      if (quiltScope === 'my') {
        const follows = getRemoteFollows();
        const byQuilt = new Map();
        for (const f of follows) {
          if (!byQuilt.has(f.quilt_url)) byQuilt.set(f.quilt_url, new Map());
          byQuilt.get(f.quilt_url).set(f.node_slug, f);
        }
        const remoteBatches = await Promise.all(
          [...byQuilt.entries()].map(async ([url, slugMap]) => {
            try {
              const res = await fetch(`${url}/api/v1/events${params}`);
              if (!res.ok) return [];
              const rd = await res.json();
              return (rd.items || [])
                .filter((e) => slugMap.has(e.node_slug))
                .map((e) => ({
                  ...e,
                  _source: url,
                  _tags: slugMap.get(e.node_slug)?.snapshot?.tags || [],
                }));
            } catch {
              return [];
            }
          })
        );
        events = sortByDate([...events, ...remoteBatches.flat()], 'starts_at');
        // The merged feed reads soonest-first like the local list.
        events.reverse();
      }
      if (seq !== loadSeq) return;
      allEvents = events;
    } catch {
      if (seq === loadSeq) allEvents = [];
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  // My Quilt lists events the person said they are going to on patches they
  // hold no relationship with
  // (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md), and those
  // patches are deliberately not in the scope=my tree: going to one night
  // does not put a patch on your quilt. The tag and search filter resolves
  // an event through patchMap, so without an entry such an event vanished
  // the moment a filter was on. Each of those patches is read by its own
  // address and added to the map; one that cannot be read still gets its
  // name from the event row, so a search by name finds it.
  async function addMarkedPatches(events) {
    const known = untrack(() => patchMap);
    const missing = new Map();
    for (const e of events) {
      if (e._source || !e.node_id || known.has(e.node_id) || missing.has(e.node_id)) continue;
      missing.set(e.node_id, e);
    }
    if (missing.size === 0) return;
    const found = await Promise.all(
      [...missing.values()].map(async (e) => {
        try {
          const data = await api(`nodes/${e.node_slug}`);
          const n = data.node || data;
          return { id: e.node_id, name: n.name, description: n.description, tags: n.tags || [] };
        } catch {
          return { id: e.node_id, name: e.node_name, description: '', tags: [] };
        }
      })
    );
    const map = new Map(untrack(() => patchMap));
    for (const patch of found) map.set(patch.id, patch);
    patchMap = map;
  }

  async function loadMore() {
    if (!listCursor) return;
    try {
      const { from, to } = dateRange;
      // The cursor pages the local list, so it carries the same scope the
      // first page was fetched with — otherwise page two is the whole quilt.
      let params = `?from=${encodeURIComponent(from)}&limit=50&after=${encodeURIComponent(listCursor)}`;
      if (to) params += `&to=${encodeURIComponent(to)}`;
      if (quiltScope === 'my') params += '&scope=my';
      const data = await api(`events${params}`);
      allEvents = [...allEvents, ...(data.items || [])];
      listCursor = data.next_cursor || '';
      hasMore = !!data.next_cursor;
    } catch {}
  }

  let filtered = $derived.by(() => {
    const tags = getSelectedTags();
    const query = getSearchQuery();
    if (tags.length === 0 && !query.trim()) return allEvents;

    const visiblePatchIds = new Set();
    for (const [id, patch] of patchMap) {
      let matches = true;
      if (tags.length > 0) {
        matches = (patch.tags || []).some(t => tags.includes(t));
      }
      if (matches && query.trim()) {
        matches = textMatches(patch.name, query) || textMatches(patch.description, query);
      }
      if (matches) visiblePatchIds.add(id);
    }
    return allEvents.filter(e => {
      // Remote events carry their own tag/name context — their patches
      // aren't in this quilt's tree.
      if (e._source) {
        let matches = true;
        if (tags.length > 0) matches = (e._tags || []).some(t => tags.includes(t));
        if (matches && query.trim()) {
          matches = textMatches(e.title, query) || textMatches(e.node_name, query);
        }
        return matches;
      }
      return visiblePatchIds.has(e.node_id);
    });
  });

  // The feeds offered here are the quilt's, not a person's: a tag's when the
  // filter names tags, the whole quilt's otherwise. My Quilt has its own
  // private calendar in Account settings, so nothing is offered there.
  let showSubscribe = $state(false);
  let feedTags = $derived(getSelectedTags());

  const presets = [
    { id: 'any', label: 'Any date' },
    { id: 'today', label: 'Today' },
    { id: 'tomorrow', label: 'Tomorrow' },
    { id: 'weekend', label: 'This weekend' },
    { id: 'week', label: 'This week' },
    { id: 'nextweek', label: 'Next week' },
    { id: 'month', label: 'This month' },
  ];
</script>

<svelte:window onclick={handleWindowClick} />

<div class="events-page">
  <!-- On a phone the heading and both filters share one line while the
       chips are hidden: the date button and the funnel ride at the right of
       the heading. Shown, the chips take the line below. -->
  <div class="events-top">
  <div class="events-header">
    <h1>Events</h1>
  </div>

  <!-- The filter chips: the page's own top-of-flow home (docs/adr/033). -->
  <FilterChips variant="flow" />

  <!-- Date filter -->
  <div class="date-filter">
    <button class="date-filter-btn" class:active={datePreset !== 'any'} onclick={() => { dateFilterOpen = !dateFilterOpen; showCustomPicker = false; }}>
      <CalendarBlank size={14} weight="duotone" />
      <span class="date-filter-label">{dateLabel}</span>
      <span class="chevron" class:open={dateFilterOpen}><CaretDown size={10} weight="bold" /></span>
    </button>

    {#if dateFilterOpen}
      <div class="date-dropdown" onclick={(e) => e.stopPropagation()}>
        {#if showCustomPicker}
          <!-- Custom date range picker -->
          <button class="dropdown-back" onclick={() => { showCustomPicker = false; }}>
            <svg width="12" height="12" viewBox="0 0 12 12" fill="none" class="back-caret">
              <path d="M7.5 2L3.5 6l4 4" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
            </svg>
            Custom date range
          </button>
          <div class="custom-range">
            <label class="range-field">
              <span>From</span>
              <input class="lt-field" data-density="compact" type="date" bind:value={draftFrom} />
            </label>
            <label class="range-field">
              <span>To</span>
              <input class="lt-field" data-density="compact" type="date" bind:value={draftTo} />
            </label>
            <button class="apply-btn" onclick={applyCustomRange} disabled={!draftFrom}>Apply</button>
          </div>
        {:else}
          <!-- Preset list -->
          {#each presets as preset (preset.id)}
            <button class="dropdown-option" class:active={datePreset === preset.id} onclick={() => selectPreset(preset.id)}>
              <span>{preset.label}</span>
              <div class="radio-dot" class:checked={datePreset === preset.id}></div>
            </button>
          {/each}
          <div class="dropdown-divider"></div>
          <button class="dropdown-option custom-option" onclick={openCustomPicker}>
            <span>Custom date range</span>
            <svg width="12" height="12" viewBox="0 0 12 12" fill="none">
              <path d="M4.5 2l4 4-4 4" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
            </svg>
          </button>
        {/if}
      </div>
    {/if}
  </div>
  </div>

  {#if loading}
    <div class="events-empty">
      <p class="lt-muted">Loading events...</p>
    </div>
  {:else if filtered.length === 0}
    <div class="events-empty">
      {#if getSelectedTags().length > 0 || getSearchQuery().trim()}
        <!-- The filter is standing state (docs/adr/033) — when it empties
             the list, say so and offer the way out. -->
        <p class="lt-muted">
          No events match your filter{datePreset !== 'any' ? ' for this date range' : ''}.
        </p>
        <button class="lt-btn lt-btn-secondary" onclick={resetFilters}>Clear filter</button>
      {:else}
        <p class="lt-muted">No upcoming events{datePreset !== 'any' ? ' for this date range' : ''}.</p>
      {/if}
    </div>
  {:else}
    <div class="event-list">
      {#each filtered as event (`${event._source || 'local'}:${event.id}`)}
        {@const remoteTarget = event._source
          ? `/quilts/${event._source.replace(/^https?:\/\//, '')}/patches/${event.node_slug}` : null}
        <a
          href={remoteTarget || `/events/${event.id}`}
          class="event-row"
          onclick={(e) => {
            e.preventDefault();
            navigate(remoteTarget || `/events/${event.id}`);
          }}
        >
          <div class="event-date-col">
            <span class="event-date-label">{formatDate(event.starts_at, event.timezone)}</span>
            <span class="event-time-label">{formatTime(event.starts_at, event.timezone)}</span>
          </div>
          <div class="event-info">
            <div class="event-title">
              {event.title}
              <EventTierChip visibility={event.visibility} />
              {#if event.viewer_going}
                <!-- The viewer's own mark, and why an event from a patch
                     they do not follow is on My Quilt
                     (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md). -->
                <span class="lt-pill lt-tone-accent">Going</span>
              {/if}
              <EventRowFacts {event} />
              <MadeWithAI value={listAiValue(event)} />
            </div>
            {#if event.location}
              <div class="event-location">{event.location}</div>
            {/if}
            {#if event.node_name}
              <div class="event-patch">
                {event.node_name}
                {#if event._source}
                  <span class="event-source-chip">{event._source.replace(/^https?:\/\//, '')}</span>
                {/if}
                <!-- No "Community-submitted" chip here (issue #575). While
                     most patches are unclaimed it sat on most rows and told
                     a reader nothing that helps them choose. The event's own
                     page and the patch still say it (docs/adr/026). -->
              </div>
            {/if}
          </div>
        </a>
      {/each}
    </div>

    {#if hasMore}
      <button class="load-more" onclick={loadMore}>Load more events</button>
    {/if}
  {/if}

  {#if quiltScope !== 'my'}
    <div class="subscribe">
      <button class="lt-btn lt-btn-ghost lt-btn-sm" aria-expanded={showSubscribe} onclick={() => (showSubscribe = !showSubscribe)}>Subscribe</button>
      {#if showSubscribe}
        <div class="subscribe-panel">
          {#each feedTags as tag (tag)}
            {#if feedTags.length > 1}<h2 class="feed-tag">{tag}</h2>{/if}
            <SubscribeFeeds {tag} />
          {:else}
            <SubscribeFeeds />
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .events-page {
    max-width: var(--pw-measure);
    margin: 0 auto;
    /* Padding comes from SocialShell's .social-main container (issue #17). */
  }

  .events-header {
    margin-bottom: 1rem;
  }

  .event-source-chip {
    display: inline-block;
    margin-left: 6px;
    font-size: 0.68rem;
    font-weight: 700;
    padding: 0 7px;
    border-radius: 999px;
    border: 1px solid var(--color-border);
    color: var(--color-text-muted);
  }

  .events-header h1 {
    font-size: 1.5rem;
    font-weight: 700;
  }

  /* ================================================================
     DATE FILTER
     ================================================================ */
  .date-filter {
    position: relative;
    margin-bottom: 1.5rem;
  }

  @media (max-width: 768px) {
    .events-top {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.5rem;
      margin-bottom: 1.5rem;
    }

    .events-top .events-header {
      flex: 1 0 auto;
      margin-bottom: 0;
    }

    .events-top .date-filter {
      order: 1;
      min-width: 0;
      margin-bottom: 0;
    }

    /* A custom range is the one long label; it gives way before the line
       does. */
    .events-top .date-filter-label {
      max-width: 42vw;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    /* At the right edge now, so the menu opens leftward and stays on
       screen. */
    .events-top .date-dropdown {
      left: auto;
      right: 0;
      max-width: calc(100vw - 2rem);
    }

    /* The chips come first in the source; collapsed, the funnel closes the
       line, and shown, the chips take a line of their own below it. */
    .events-top :global(.chips) {
      order: 3;
      width: 100%;
      margin-bottom: 0;
    }

    .events-top :global(.chips.collapsed) {
      order: 2;
      width: auto;
    }
  }

  .date-filter-btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 12px;
    border: 1px solid var(--color-border);
    border-radius: 999px;
    background: var(--color-surface);
    color: var(--color-text);
    font-size: 0.85rem;
    font-weight: 500;
    cursor: pointer;
    transition: border-color 150ms ease;
  }

  .date-filter-btn:hover {
    border-color: var(--color-primary);
  }

  .date-filter-btn.active {
    border-color: var(--color-primary);
    color: var(--color-primary);
  }

  .chevron {
    transition: transform 150ms ease;
  }

  .chevron.open {
    transform: rotate(180deg);
  }

  .date-dropdown {
    position: absolute;
    top: calc(100% + 6px);
    left: 0;
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 4px 20px var(--color-shadow);
    min-width: 260px;
    z-index: 100;
    overflow: hidden;
    padding: 4px;
  }

  .dropdown-option {
    display: flex;
    align-items: center;
    justify-content: space-between;
    width: 100%;
    padding: 10px 12px;
    border: none;
    background: none;
    color: var(--color-text);
    font-size: 0.88rem;
    cursor: pointer;
    text-align: left;
    border-radius: 4px;
    transition: background 100ms ease;
  }

  .dropdown-option:hover {
    background: var(--color-overlay);
  }

  .dropdown-option.active {
    font-weight: 600;
  }

  .radio-dot {
    width: 18px;
    height: 18px;
    border-radius: 50%;
    border: 2px solid var(--color-border);
    flex-shrink: 0;
    transition: border-color 150ms ease;
  }

  .radio-dot.checked {
    border-color: var(--color-primary);
    border-width: 5px;
  }

  .custom-option svg {
    color: var(--color-text-muted);
  }

  .dropdown-divider {
    height: 1px;
    background: var(--color-border);
    margin: 4px 8px;
  }

  .dropdown-back {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 10px 12px;
    border: none;
    border-bottom: 1px solid var(--color-border);
    background: none;
    color: var(--color-text);
    font-size: 0.88rem;
    font-weight: 600;
    cursor: pointer;
    text-align: left;
    margin-bottom: 4px;
  }

  .dropdown-back:hover {
    color: var(--color-primary);
  }

  .custom-range {
    padding: 8px 12px 12px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .range-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .range-field span {
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--color-text-muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .apply-btn {
    padding: 8px 16px;
    border: none;
    border-radius: var(--radius);
    background: var(--color-primary);
    color: var(--color-btn-on-primary);
    font-size: 0.85rem;
    font-weight: 600;
    cursor: pointer;
    transition: opacity 150ms ease;
  }

  .apply-btn:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .apply-btn:not(:disabled):hover {
    opacity: 0.9;
  }

  /* ================================================================
     EVENT LIST
     ================================================================ */
  .events-empty {
    text-align: center;
    padding: 3rem 0;
  }

  .event-list {
    display: flex;
    flex-direction: column;
  }

  .event-row {
    display: flex;
    gap: 1rem;
    padding: 0.75rem 0.5rem;
    text-decoration: none;
    color: var(--color-text);
    border-bottom: 1px solid var(--color-border);
    border-radius: var(--radius);
    transition: background 100ms ease;
  }

  .event-row:last-child {
    border-bottom: none;
  }

  .event-row:hover {
    background: var(--color-overlay);
    text-decoration: none;
  }

  .event-date-col {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    min-width: 6rem;
    flex-shrink: 0;
  }

  .event-date-label {
    font-size: 0.82rem;
    font-weight: 600;
    color: var(--color-primary);
  }

  .event-time-label {
    font-size: 0.75rem;
    color: var(--color-text-muted);
  }

  .event-info {
    flex: 1;
    min-width: 0;
  }

  .event-title {
    font-size: 0.92rem;
    font-weight: 600;
    margin-bottom: 2px;
  }

  .event-location {
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }

  .event-patch {
    font-size: 0.75rem;
    color: var(--color-primary);
    margin-top: 2px;
  }

  .load-more {
    display: block;
    width: 100%;
    padding: 0.6rem;
    margin-top: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: none;
    color: var(--color-text-muted);
    font-size: 0.85rem;
    cursor: pointer;
    transition: border-color 150ms ease, color 150ms ease;
  }

  .subscribe {
    margin-top: 1.5rem;
  }

  .subscribe-panel {
    margin-top: 0.5rem;
    padding: 0.75rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
  }

  .feed-tag {
    font-size: 0.85rem;
    font-weight: 600;
    margin: 0.75rem 0 0;
  }

  .feed-tag:first-child {
    margin-top: 0;
  }

  .load-more:hover {
    border-color: var(--color-primary);
    color: var(--color-primary);
  }
</style>
