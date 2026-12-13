<script>
  import { getContext, onDestroy } from 'svelte';
  import { api } from '../lib/api.js';
  import { formatEventTime, reinterpretUTCAsLocal } from '../lib/datetime.js';
  import { showToast } from '../stores/toast.svelte.js';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import ListingCalendars from '../components/ListingCalendars.svelte';
  import { relTime } from '../lib/relTime.js';
  import { ltFold } from '../lib/lt.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);

  let sources = $state([]);
  let loading = $state(true);
  let newUrl = $state('');
  let adding = $state(false);
  let syncing = $state({});
  let pollTimer = null;

  $effect(() => {
    if (slug) {
      loadSources();
    }
  });

  onDestroy(() => clearTimeout(pollTimer));

  async function loadSources() {
    loading = true;
    try {
      const data = await api(`nodes/${slug}/event-sources`);
      sources = data.items || [];
      schedulePoll();
    } catch (e) {
      showToast('Failed to load event sources', 'error');
    } finally {
      loading = false;
    }
  }

  // A just-attached source syncs in the background; poll until it
  // settles so the row's status updates without a manual refresh.
  function schedulePoll() {
    clearTimeout(pollTimer);
    if (sources.some((s) => s.status === 'pending')) {
      pollTimer = setTimeout(async () => {
        try {
          const data = await api(`nodes/${slug}/event-sources`);
          sources = data.items || [];
        } catch (e) {
          // Next poll or manual action will surface it.
        }
        schedulePoll();
      }, 2000);
    }
  }

  async function addSource(e) {
    e.preventDefault();
    if (!newUrl.trim()) return;
    adding = true;
    try {
      await api(`nodes/${slug}/event-sources`, {
        method: 'POST',
        body: { url: newUrl.trim(), visibility: newVisibility },
      });
      newUrl = '';
      newVisibility = 'public';
      await loadSources();
    } catch (err) {
      showToast(err.message || 'Failed to attach feed', 'error');
    } finally {
      adding = false;
    }
  }

  // Per-source saves in flight, so one row's checkbox cannot be clicked
  // twice while its request is out.
  let correcting = $state({});

  // What flipping the switch would do to a real event on this source —
  // shown before saving rather than discovered after a sync (docs/adr/073).
  // Both times render in the patch's own zone, because "3:00 PM to 7:00 PM"
  // is the comparison an admin can check against the venue's page; the
  // stored instants are not.
  function previewFor(source) {
    if (source.local_time_stamped_utc) return null; // already corrected
    if (!source.sample_starts_at || !source.timezone) return null;
    const corrected = reinterpretUTCAsLocal(source.sample_starts_at, source.timezone);
    // Compare instants, not strings: the server writes `…:00Z` and the
    // conversion hands back `…:00.000Z`, so a patch on UTC showed a move
    // from 11:00 PM to 11:00 PM.
    if (Date.parse(corrected) === Date.parse(source.sample_starts_at)) return null;
    return {
      before: formatEventTime(source.sample_starts_at, source.timezone),
      after: formatEventTime(corrected, source.timezone),
    };
  }

  // The default tier for the events a feed brings in
  // (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-
  // allows.md). It applies when a row is inserted, so changing it moves the
  // events that arrive next and leaves the ones already here alone — which
  // is the point: a tier changed on one imported night survives every later
  // sync.
  const TIER_LABELS = {
    public: 'Public',
    followers: 'Followers',
    members: 'Members only',
  };
  let newVisibility = $state('public');
  let retiering = $state({});

  async function setSourceVisibility(id, value) {
    retiering = { ...retiering, [id]: true };
    try {
      const updated = await api(`nodes/${slug}/event-sources/${id}`, {
        method: 'PATCH',
        body: { visibility: value },
      });
      sources = sources.map((s) => (s.id === id ? updated : s));
      showToast('Saved. Events already imported keep the tier they have.', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
      sources = [...sources];
    }
    retiering = { ...retiering, [id]: false };
  }

  async function setStampedUTC(id, value) {
    correcting = { ...correcting, [id]: true };
    try {
      const updated = await api(`nodes/${slug}/event-sources/${id}`, {
        method: 'PATCH',
        body: { local_time_stamped_utc: value },
      });
      sources = sources.map((s) => (s.id === id ? updated : s));
      showToast(
        value
          ? "Saved. Sync now to rewrite this source's times"
          : 'Saved. This feed will be taken at its word again',
        'success',
      );
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
      // Put the checkbox back where the server still has it.
      sources = [...sources];
    }
    correcting = { ...correcting, [id]: false };
  }

  async function removeSource(id) {
    try {
      await api(`nodes/${slug}/event-sources/${id}`, { method: 'DELETE' });
      showToast('Event source removed', 'info');
      await loadSources();
    } catch (e) {
      showToast('Failed to remove event source', 'error');
    }
  }

  async function syncNow(id) {
    syncing = { ...syncing, [id]: true };
    try {
      const updated = await api(`nodes/${slug}/event-sources/${id}/sync`, { method: 'POST' });
      sources = sources.map((s) => (s.id === id ? updated : s));
      if (updated.status === 'ok') {
        showToast('Synced', 'info');
      }
    } catch (err) {
      showToast(err.message || 'Sync failed', 'error');
      loadSources();
    } finally {
      syncing = { ...syncing, [id]: false };
    }
  }

  function hostOf(url) {
    try {
      return new URL(url).host;
    } catch (e) {
      return url;
    }
  }
</script>

<div class="lt-fade-in">
  <h2>Event Sources</h2>
  <!-- On a phone this 52-word explanation sat above the only control on
       the page, so it folds there. Open, and unlabelled, on a wide screen. -->
  <details class="lt-fold intro-fold" use:ltFold>
    <summary>What works?</summary>
    <p class="lt-muted subtitle">
      Calendar feeds this patch pulls events from. Paste an ICS address (a
      Google Calendar's secret address, the calendar feed from your website),
      an events page from Squarespace, Humanitix, and similar sites, or an
      atproto handle whose calendar you want to follow.
      Imported events publish directly and stay in step with the feed.
    </p>
  </details>

  {#if loading}
    <p class="lt-muted" style="padding: 2rem 0;">Loading...</p>
  {:else}
    {#if sources.length > 0}
      <ul class="source-list">
        {#each sources as source (source.id)}
          <li class="source-row">
            <div class="source-info">
              <span class="source-host">{hostOf(source.url)}</span>
              <span class="source-url lt-muted">{source.url}</span>
              <span class="source-status">
                {#if source.status === 'pending'}
                  <span class="lt-muted">First sync in progress…</span>
                {:else if source.status === 'error'}
                  <span class="status-error">Sync failed{source.last_error ? `: ${source.last_error}` : ''}</span>
                {:else}
                  <span class="lt-muted">
                    {source.event_count} {source.event_count === 1 ? 'event' : 'events'}
                    {#if relTime(source.last_success_at)}· synced {relTime(source.last_success_at)}{/if}
                  </span>
                {/if}
              </span>
            </div>
            <div class="source-correction">
              <label class="lt-label source-tier" for="tier-{source.id}">Who can see these events</label>
              <select
                class="lt-field tier-select"
                id="tier-{source.id}"
                value={source.visibility || 'public'}
                disabled={!!retiering[source.id]}
                onchange={(e) => setSourceVisibility(source.id, e.target.value)}
              >
                {#each Object.entries(TIER_LABELS) as [tier, label] (tier)}
                  <option value={tier}>{label}</option>
                {/each}
              </select>
              <p class="lt-hint correction-hint tier-hint">
                Applies to events imported from now on. Anything but Public
                also stops them federating to other quilts.
              </p>
            </div>
            <div class="source-correction">
              <label class="lt-check correction-toggle">
                <input
                  type="checkbox"
                  checked={source.local_time_stamped_utc}
                  disabled={!!correcting[source.id]}
                  onchange={(e) => setStampedUTC(source.id, e.target.checked)}
                />
                <span>This calendar publishes local times as UTC</span>
              </label>
              <p class="lt-hint correction-hint">
                Only if this feed's times run hours earlier than the venue's own
                page. The next sync rewrites its events.
                {#if previewFor(source)}
                  <br />Its next event would move from
                  <strong>{previewFor(source).before}</strong> to
                  <strong>{previewFor(source).after}</strong>.
                {/if}
              </p>
            </div>
            <div class="lt-actions source-actions">
              <button
                class="lt-btn lt-btn-secondary lt-btn-sm"
                disabled={syncing[source.id] || source.status === 'pending'}
                onclick={() => syncNow(source.id)}
              >{syncing[source.id] ? 'Syncing…' : 'Sync now'}</button>
              <ConfirmAction
                label="Remove"
                confirmLabel="Yes, remove it and its upcoming events"
                variant="danger"
                onConfirm={() => removeSource(source.id)}
              />
            </div>
          </li>
        {/each}
      </ul>
    {:else}
      <p class="lt-muted empty">No event sources yet.</p>
    {/if}

    <form class="add-form" onsubmit={addSource}>
      <!-- Deliberately type="text": an atproto handle is a bare domain
           (docs/adr/064), and type="url" makes the browser refuse to submit
           one before the server ever sees it. The server validates. -->
      <input
        class="lt-field"
        type="text"
        inputmode="url"
        placeholder="https://…/basic.ics  or  an atproto handle"
        bind:value={newUrl}
        disabled={adding}
      />
      <select class="lt-field tier-select" bind:value={newVisibility} disabled={adding} aria-label="Who can see these events">
        {#each Object.entries(TIER_LABELS) as [tier, label] (tier)}
          <option value={tier}>{label}</option>
        {/each}
      </select>
      <button class="lt-btn lt-btn-primary" type="submit" disabled={adding || !newUrl.trim()}>
        {adding ? 'Attaching…' : 'Attach feed'}
      </button>
    </form>
    <p class="lt-hint hint">
      Removing a source keeps past events and removes upcoming imported ones.
    </p>
  {/if}

  <ListingCalendars />
</div>

<style>
  .source-correction {
    grid-column: 1 / -1;
    margin-top: 0.5rem;
  }
  .correction-toggle {
    font-size: 0.9rem;
  }
  .correction-hint {
    margin: 0.25rem 0 0 1.6rem;
    max-width: 38rem;
  }
  /* The checkbox hint indents to sit under its label's text; the select
     has no box beside it, so its hint starts at the edge. */
  .tier-hint {
    margin-left: 0;
  }
  .source-tier {
    margin-bottom: 0.25rem;
  }
  /* Fits "Members only". Chromium's styled select is as wide as the
     choice showing, so beside the feed URL it pushed Attach feed along. */
  .tier-select {
    min-width: 9.75em;
  }

  h2 {
    font-size: 1.2rem;
    margin-bottom: 0.25rem;
  }

  .subtitle {
    font-size: 0.85rem;
    margin-bottom: 1.5rem;
  }

  .source-list {
    list-style: none;
    padding: 0;
    margin: 0 0 1.5rem;
  }

  /* A grid, not a flex row: the name and the buttons share the top line
     and each setting takes a full-width line under them. As a flex row the
     settings sat beside the name, and a long host ran under the label. */
  .source-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: start;
    column-gap: 1rem;
    padding: 0.75rem 0;
    border-bottom: 1px solid var(--color-border);
  }

  .source-info {
    grid-column: 1;
    grid-row: 1;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    min-width: 0;
  }

  .source-host {
    font-size: 0.92rem;
    font-weight: 500;
    overflow-wrap: anywhere;
  }

  .source-url {
    font-size: 0.75rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .source-status {
    font-size: 0.8rem;
  }

  .status-error {
    color: var(--color-error);
  }

  .source-actions {
    grid-column: 2;
    grid-row: 1;
  }

  .add-form {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }

  .add-form input {
    flex: 1;
    min-width: 0;
  }

  .hint {
    margin-top: 0.5rem;
  }

  .empty {
    padding: 1rem 0;
  }

  /* A phone: the address gets the full width, the tier and the button share
     the line below. In one row the select (full width on phones, app.css)
     took the space and left the URL field 26px wide. */
  @media (max-width: 640px) {
    /* Beside the buttons a host had about 170px and broke mid-word; the
       buttons take their own line under it instead. */
    .source-info,
    .source-actions {
      grid-column: 1 / -1;
    }

    .source-actions {
      grid-row: 2;
      margin-top: 0.5rem;
    }

    .add-form {
      flex-wrap: wrap;
    }

    .add-form input {
      flex: 1 1 100%;
    }

    .add-form select {
      flex: 1 1 auto;
    }

    .add-form .lt-btn {
      white-space: nowrap;
    }
  }

  .intro-fold > summary {
    display: inline-flex;
    align-items: center;
    min-height: 44px;
    font-size: 0.9rem;
    color: var(--color-primary);
    cursor: pointer;
  }

  /* Held open on a wide screen (ltFold), where the words are just there. */
  .intro-fold:global([data-held]) > summary {
    display: none;
  }
</style>
