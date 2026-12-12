<script>
  import { getContext } from 'svelte';
  import { DotsThree } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { ltMenu } from '../lib/lt.js';
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import { parseCsv, rowsToEvents, TEMPLATE_CSV } from '../lib/eventCsv.js';
  import {
    formatEventDate as formatDate,
    formatEventTime as formatTime,
    dayStart,
    dayEnd,
  } from '../lib/datetime.js';
  import { getSubmissionsEnabled } from '../stores/quilt.svelte.js';
  import { eventPostingRight } from '../lib/patchWorkspace.js';
  import { showToast } from '../stores/toast.svelte.js';
  import SubscribeFeeds from '../components/SubscribeFeeds.svelte';
  import SegmentedControl from '../components/SegmentedControl.svelte';
  import EventTierChip from '../components/EventTierChip.svelte';
  import MadeWithAI from '../components/MadeWithAI.svelte';
  import { listAiValue } from '../lib/aiUse.js';
  import EventRowFacts from '../components/EventRowFacts.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let membershipRole = $derived(patch.value.membershipRole);
  let isUnclaimed = $derived(patch.value.isUnclaimed);
  let viewerTrusted = $derived(patch.value.viewerTrusted === true);
  let node = $derived(patch.value.node);

  // follower_permissions.events used to hide this whole tab from a
  // follower (docs/adr/050 named that a costume: the same public events
  // are on the quilt, the map, /events, the ICS feed and the link, so
  // withholding the tab withheld nothing). Since
  // docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md
  // the switch is a ceiling enforced in Go on every read path, so this page
  // shows the tab and renders whatever the server already answers for this
  // viewer — a follower on a switch-off patch gets that patch's public
  // events, the same list every other surface gives them.

  // Review is owed to whoever owns the calendar (docs/adr/026): patch
  // admins here, and the instance admin for unclaimed patches.
  let canReview = $derived(patch.value.isAdmin || isInstanceAdmin());

  // What posting an event here would do — the same helper the patch profile
  // asks, so the two surfaces cannot disagree about whether this person has a
  // door at all (docs/adr/026). They did: this page asked its own question,
  // and asked it inside an else-if chain that bulk upload answered first, so
  // an instance admin or a trusted contributor was offered a CSV importer and
  // no way to post a single event.
  let postingRight = $derived(eventPostingRight({
    signedIn: isLoggedIn(),
    isInstanceAdmin: isInstanceAdmin(),
    viewerTrusted,
    isUnclaimed,
    isBanned: patch.value.isBanned,
    // Not `isMember`: the patch context sets it for followers too.
    isMemberOrAdmin: membershipRole === 'member' || membershipRole === 'admin',
    submissionsEnabled: getSubmissionsEnabled(),
    acceptSuggestions: node?.accept_event_suggestions === true,
    hasMoved: !!node?.moved_to,
  }));

  let events = $state([]);
  let loading = $state(true);
  let loadingMore = $state(false);
  let nextCursor = $state('');

  // An agenda, not a month: upcoming events soonest first, or past ones
  // most recent first, a page at a time with "Show more". It used to show
  // one month with arrows, which made a reader step through empty months
  // to find the next thing on and split one week across two pages. Before
  // that it asked for the whole calendar with no bounds, which the server
  // answers oldest first: Tellus360 has 264 events and this tab showed the
  // 20 from 2024. Both lists here are bounded and ordered for what they
  // show, and both read past their first page.
  //
  // The line between them is the start of the reader's today, not this
  // instant, so a show that began an hour ago is still under Today rather
  // than gone from Upcoming and filed as history.
  let view = $state('upcoming');
  const PAGE = 30;

  function listParams(which) {
    const today = new Date();
    if (which === 'past') {
      const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1);
      // include_past lifts the server's own "upcoming" floor; `to` is the
      // real bound. order=desc puts last week above last year.
      return { node_slug: slug, include_past: 'true', to: dayEnd(yesterday), order: 'desc', limit: String(PAGE) };
    }
    return { node_slug: slug, from: dayStart(today), limit: String(PAGE) };
  }

  let submissions = $state([]);
  let decliningId = $state('');
  let declineNote = $state('');
  let reviewing = $state(false);

  $effect(() => {
    if (slug) loadEvents(view);
  });

  $effect(() => {
    if (slug && canReview) loadSubmissions();
  });

  // Which request is current, so a list someone switched away from cannot
  // land on top of the one they switched to.
  let loadSeq = 0;

  async function loadEvents(which = view) {
    const seq = ++loadSeq;
    loading = true;
    let found = [];
    let cursor = '';
    try {
      const data = await api(`events?${new URLSearchParams(listParams(which))}`);
      found = data?.items || [];
      cursor = data?.next_cursor || '';
    } catch {
      found = [];
    }
    if (seq !== loadSeq) return;
    events = found;
    nextCursor = cursor;
    loading = false;
  }

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    const seq = loadSeq;
    loadingMore = true;
    try {
      const query = new URLSearchParams({ ...listParams(view), after: nextCursor });
      const data = await api(`events?${query}`);
      if (seq !== loadSeq) return;
      events = [...events, ...(data?.items || [])];
      nextCursor = data?.next_cursor || '';
    } catch (e) {
      showToast(e.message || 'Could not load more events', 'error');
    } finally {
      loadingMore = false;
    }
  }

  // Rows grouped under the day they fall on, read in each event's own zone
  // as the rows always were. Consecutive rows only: the list is already in
  // date order, so a day never comes back further down.
  let days = $derived.by(() => {
    const out = [];
    for (const event of events) {
      const dateLabel = formatDate(event.starts_at, event.timezone);
      const last = out[out.length - 1];
      if (last && last.dateLabel === dateLabel) last.events.push(event);
      else out.push({ dateLabel, nearLabel: relativeDay(event.starts_at, event.timezone), events: [event] });
    }
    return out;
  });

  // "Today" and "Tomorrow" over the date, the way an agenda reads. Compared
  // as formatted dates in the event's zone, so the word and the date under
  // it can never name two different days.
  function relativeDay(iso, tz) {
    const label = formatDate(iso, tz);
    const now = new Date();
    if (label === formatDate(now.toISOString(), tz)) return 'Today';
    const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 12);
    if (label === formatDate(tomorrow.toISOString(), tz)) return 'Tomorrow';
    return '';
  }

  async function loadSubmissions() {
    try {
      const data = await api(`nodes/${slug}/event-submissions`);
      submissions = data.items || [];
    } catch {
      submissions = [];
    }
  }

  // The patch's own grant, offered where the cost it waives is being paid
  // (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
  // decision 6): a line under Approve, unchecked, because approving one
  // event is a judgement about the event. Only a patch admin is offered it.
  // An instance admin who can still review here does not decide who keeps
  // this calendar, and the server refuses them.
  let canGiveTrust = $derived(patch.value.isAdmin === true && !isUnclaimed);
  let trustOffer = $state({});
  let invitedSubmitters = $state({});
  let invitingSubmitter = $state(false);

  function submitterName(sub) {
    return sub.submitter_display_name || sub.submitter_username || 'this person';
  }

  // Membership offered beside the grant: an admin handing somebody the
  // calendar is shown, at that moment, that a say in the patch is also
  // theirs to offer. The existing invitation, which the person accepts.
  async function inviteSubmitter(sub) {
    if (invitingSubmitter || !sub.submitter_username) return;
    invitingSubmitter = true;
    try {
      await api(`nodes/${slug}/invitations`, { method: 'POST', body: { username: sub.submitter_username } });
      invitedSubmitters = { ...invitedSubmitters, [sub.created_by]: true };
      showToast('Invitation sent', 'success');
    } catch (e) {
      showToast(e.message || 'Could not invite', 'error');
    } finally {
      invitingSubmitter = false;
    }
  }

  async function review(id, action, note = '') {
    reviewing = true;
    try {
      const body = { action };
      if (note.trim()) body.note = note.trim();
      const reviewed = submissions.find((s) => s.id === id);
      if (action === 'approve' && canGiveTrust && trustOffer[id]) body.grant_trust = true;
      const res = await api(`events/${id}/review`, { method: 'PATCH', body });
      showToast(
        action !== 'approve'
          ? 'Suggestion declined'
          : res?.trust === 'granted' && reviewed
            ? `Event approved. ${submitterName(reviewed)} now posts here without review.`
            : 'Event approved',
        'success'
      );
      decliningId = '';
      declineNote = '';
      await Promise.all([loadSubmissions(), loadEvents()]);
    } catch (e) {
      showToast(e.message || 'Failed to review', 'error');
    } finally {
      reviewing = false;
    }
  }

  // Bulk upload is an admin act: patch admins on active patches, the
  // instance admin and trusted contributors on unclaimed ones. Members
  // create events one at a time.
  let canBulkUpload = $derived(
    isUnclaimed
      ? (isInstanceAdmin() || viewerTrusted)
      : (patch.value.isAdmin || isInstanceAdmin())
  );

  // A trusted contributor who is not a patch admin (there are none — this
  // patch is unclaimed) or instance admin has no Settings tab at all
  // (workspaceTabs only grants one to isAdmin), so the door to Event
  // Sources lives here instead, beside the other calendar-owner controls.
  let showSourcesLink = $derived(isUnclaimed && viewerTrusted && !patch.value.isAdmin);

  let showUpload = $state(false);
  let uploadFileName = $state('');
  let uploadEvents = $state([]);
  let uploadErrors = $state([]);
  let uploading = $state(false);

  function onUploadFile(e) {
    const file = e.target.files?.[0];
    if (!file) return;
    uploadFileName = file.name;
    const reader = new FileReader();
    reader.onload = () => {
      const { events: evts, errors } = rowsToEvents(parseCsv(String(reader.result)));
      uploadEvents = evts;
      uploadErrors = errors;
    };
    reader.readAsText(file);
  }

  async function confirmUpload() {
    uploading = true;
    try {
      const res = await api(`nodes/${slug}/events/bulk`, {
        method: 'POST',
        body: { events: uploadEvents },
      });
      showToast(
        res.skipped > 0
          ? `Created ${res.created} events (${res.skipped} already on the calendar)`
          : `Created ${res.created} events`
      );
      resetUpload();
      showUpload = false;
      await loadEvents();
    } catch (err) {
      showToast(err.message || 'Upload failed', 'error');
    } finally {
      uploading = false;
    }
  }

  function resetUpload() {
    uploadFileName = '';
    uploadEvents = [];
    uploadErrors = [];
  }

  function downloadTemplate() {
    const url = URL.createObjectURL(new Blob([TEMPLATE_CSV], { type: 'text/csv' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = 'events-template.csv';
    a.click();
    URL.revokeObjectURL(url);
  }

  // Shown only when the sheet had a link column, so the common upload
  // keeps its three columns. Host only: the preview is for catching a
  // column read wrong, and a full ticket URL would swamp the row.
  let uploadHasLinks = $derived(uploadEvents.some((ev) => ev.event_url));

  function previewHost(url) {
    try {
      return new URL(url).host.replace(/^www\./, '');
    } catch {
      return '';
    }
  }

  function previewWhen(iso) {
    return new Date(iso).toLocaleString('en-US', {
      month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit',
    });
  }

  // Subscribable feeds exist only for public patches (docs/adr/031).
  let showSubscribe = $state(false);
  let feedAvailable = $derived(node?.visibility === 'public');

  // The calendar-owner and once-a-while acts live behind one menu, so the
  // toolbar holds only what a visit needs: which list, and the door to
  // post. Each item opens its panel under the toolbar, as before.
  let menuEl = $state(null);
  let hasMenu = $derived(feedAvailable || canBulkUpload || showSourcesLink);

</script>

<div class="events-page">
  <div class="events-header">
    <SegmentedControl
      label="Which events"
      value={view}
      options={[{ value: 'upcoming', label: 'Upcoming' }, { value: 'past', label: 'Past' }]}
      onchange={(v) => { view = v; }}
    />
    <span class="header-buttons">
      {#if postingRight !== 'none'}
        <!-- Always carries ?node=: this is the door to this patch's calendar,
             and dropping the slug lands people on an unscoped form asking
             which patch they meant. -->
        <a
          href="/events/new?node={slug}"
          class="lt-btn lt-btn-primary lt-btn-sm"
          onclick={(e) => { e.preventDefault(); navigate(`/events/new?node=${slug}`); }}
        >{postingRight === 'direct' ? 'New event' : 'Suggest an event'}</a>
      {/if}
      {#if hasMenu}
        <span class="overflow-container">
          <button
            class="overflow-trigger"
            aria-label="More event actions"
            title="More event actions"
            use:ltMenu={{ list: menuEl, align: 'end' }}
          >
            <DotsThree size={20} weight="bold" />
          </button>
          <div class="lt-popover lt-menu" bind:this={menuEl}>
            {#if feedAvailable}
              <button class="lt-menu-item" onclick={() => { showSubscribe = !showSubscribe; }}>Subscribe</button>
            {/if}
            {#if canBulkUpload}
              <button class="lt-menu-item" onclick={() => { showUpload = !showUpload; }}>Upload events</button>
            {/if}
            {#if showSourcesLink}
              <!-- The only door to Event Sources a trusted contributor has: the
                   Settings tab itself is admin-only (workspaceTabs), so this
                   patch has none to click. The route's own gate accepts
                   viewer_trusted, so this just needs to point there. -->
              <a
                href="/patches/{slug}/settings/sources"
                class="lt-menu-item"
                onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/settings/sources`); }}
              >Event sources</a>
            {/if}
          </div>
        </span>
      {/if}
    </span>
  </div>

  <!-- Under the toolbar, not in it: a sentence there pushed the menu onto
       a row of its own on a phone. -->
  {#if postingRight === 'none'}
    <p class="role-prompt lt-muted">
      {membershipRole === 'follower' ? 'Become a member to create events.' : 'Join this patch to create events.'}
    </p>
  {:else if postingRight === 'suggest'}
    <!-- The way out of the review queue, for somebody who keeps meeting it
         (decision 11): the trust ask on an unclaimed patch, joining on an
         active one. The page decides which. -->
    <p class="role-prompt lt-muted">
      Add events here often?
      <a href="/patches/{slug}/contribute" onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/contribute`); }}>Skip the review.</a>
    </p>
  {/if}

  {#if showUpload && canBulkUpload}
    <div class="upload-panel">
      <div class="upload-row">
        <input type="file" accept=".csv,text/csv" onchange={onUploadFile} disabled={uploading} />
        <button class="lt-btn-link" onclick={downloadTemplate}>Download template</button>
      </div>

      {#if uploadErrors.length > 0}
        <ul class="upload-errors">
          {#each uploadErrors as err}
            <li>{err.row > 0 ? `Row ${err.row}: ` : ''}{err.message}</li>
          {/each}
        </ul>
      {/if}

      {#if uploadEvents.length > 0}
        <div class="upload-preview">
          <table>
            <thead>
              <tr>
                <th>When</th><th>Title</th><th>Location</th>
                {#if uploadHasLinks}<th>Link</th>{/if}
              </tr>
            </thead>
            <tbody>
              {#each uploadEvents.slice(0, 8) as ev}
                <tr>
                  <td>{previewWhen(ev.starts_at)}</td>
                  <td>{ev.title}</td>
                  <td>{ev.location || ''}</td>
                  {#if uploadHasLinks}<td>{ev.event_url ? previewHost(ev.event_url) : ''}</td>{/if}
                </tr>
              {/each}
            </tbody>
          </table>
          {#if uploadEvents.length > 8}
            <p class="lt-muted upload-more">…and {uploadEvents.length - 8} more</p>
          {/if}
        </div>
        <div class="upload-actions">
          <button
            class="lt-btn lt-btn-primary lt-btn-sm"
            onclick={confirmUpload}
            disabled={uploading || uploadErrors.length > 0}
          >{uploading ? 'Uploading…' : `Create ${uploadEvents.length} ${uploadEvents.length === 1 ? 'event' : 'events'}`}</button>
          <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { resetUpload(); showUpload = false; }} disabled={uploading}>Cancel</button>
          {#if uploadErrors.length > 0}
            <span class="lt-muted upload-fix-note">Fix the rows above and re-pick the file.</span>
          {/if}
        </div>
      {:else if uploadFileName && uploadErrors.length === 0}
        <p class="lt-muted">No events found in {uploadFileName}.</p>
      {/if}

      <p class="lt-muted upload-hint">
        Times are read in your timezone. Rows matching an event already on the
        calendar are skipped, so re-uploading a corrected file is safe.
      </p>
    </div>
  {/if}

  {#if showSubscribe && feedAvailable}
    <div class="subscribe-panel">
      <SubscribeFeeds {slug} />
    </div>
  {/if}

  {#if canReview && submissions.length > 0}
    <section class="suggested-section">
      <h3 class="suggested-title">Suggested events</h3>
      {#each submissions as sub (sub.id)}
        <div class="suggested-card">
          <div class="suggested-main">
            <span class="suggested-event-title">{sub.title}</span>
            <span class="suggested-meta lt-muted">
              {formatDate(sub.starts_at, sub.timezone)} &middot; {formatTime(sub.starts_at, sub.timezone)}
              {#if sub.location} &middot; {sub.location}{/if}
            </span>
            {#if sub.description}
              <p class="suggested-desc lt-muted">{sub.description}</p>
            {/if}
            <span class="suggested-meta lt-muted">
              Suggested by {sub.submitter_display_name || sub.submitter_username || 'unknown'}
            </span>
          </div>
          {#if canGiveTrust && sub.submitter_standing === 'none' && decliningId !== sub.id}
            <label class="trust-offer">
              <input
                type="checkbox"
                checked={trustOffer[sub.id] === true}
                onchange={(e) => { trustOffer = { ...trustOffer, [sub.id]: e.currentTarget.checked }; }}
                disabled={reviewing}
              />
              Let {submitterName(sub)} post events here without review
            </label>
          {:else if canGiveTrust && sub.submitter_standing === 'trusted'}
            <span class="suggested-meta lt-muted">{submitterName(sub)} now posts here without review.</span>
          {/if}
          {#if decliningId === sub.id}
            <div class="decline-form">
              <textarea
                class="lt-field"
                rows="2"
                placeholder="Note to the submitter (optional)"
                bind:value={declineNote}
                disabled={reviewing}
              ></textarea>
              <div class="suggested-actions">
                <button class="lt-btn lt-btn-danger lt-btn-sm" onclick={() => review(sub.id, 'reject', declineNote)} disabled={reviewing}>Decline</button>
                <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { decliningId = ''; declineNote = ''; }} disabled={reviewing}>Cancel</button>
              </div>
            </div>
          {:else}
            <div class="suggested-actions">
              <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => review(sub.id, 'approve')} disabled={reviewing}>Approve</button>
              <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { decliningId = sub.id; declineNote = ''; }} disabled={reviewing}>Decline</button>
              {#if canGiveTrust && sub.submitter_username && (sub.submitter_standing === 'none' || sub.submitter_standing === 'trusted')}
                {#if invitedSubmitters[sub.created_by]}
                  <span class="suggested-meta lt-muted invite-aside">Invited to join</span>
                {:else}
                  <button
                    type="button"
                    class="lt-btn lt-btn-link lt-btn-sm invite-aside"
                    onclick={() => inviteSubmitter(sub)}
                    disabled={invitingSubmitter}
                  >Invite to join</button>
                {/if}
              {/if}
            </div>
          {/if}
        </div>
      {/each}
    </section>
  {/if}

  {#if isUnclaimed}
    <!-- Said once, above the list, rather than as a pill in the toolbar:
         it describes where these events came from, not a filter. -->
    <p class="community-note lt-muted">
      Patch unclaimed, so events are community-submitted.
    </p>
  {/if}

  {#if loading}
    <p class="lt-muted">Loading events...</p>
  {:else if events.length === 0}
    <div class="lt-empty">
      {#if view === 'past'}
        <p class="lt-empty-title">No past events.</p>
      {:else}
        <p class="lt-empty-title">No upcoming events.</p>
        <p class="lt-muted">
          <button class="lt-btn-link" onclick={() => { view = 'past'; }}>See past events</button>
        </p>
      {/if}
    </div>
  {:else}
    {#each days as day (day.dateLabel)}
      <section class="day">
        <h3 class="day-heading">
          {#if day.nearLabel}<span class="day-relative">{day.nearLabel}</span>{/if}
          <span>{day.dateLabel}</span>
        </h3>
        <ul class="event-list">
          {#each day.events as event (event.id)}
            <li>
              <a
                href="/events/{event.id}"
                class="event-row"
                onclick={(e) => { e.preventDefault(); navigate(`/events/${event.id}`); }}
              >
                <span class="event-time">{formatTime(event.starts_at, event.timezone)}</span>
                <span class="event-info">
                  <span class="event-title">
                    {event.title}
                    <EventTierChip visibility={event.visibility} />
                    <EventRowFacts {event} />
                    <MadeWithAI value={listAiValue(event)} />
                  </span>
                  {#if event.location}
                    <span class="event-detail">{event.location}</span>
                  {/if}
                </span>
              </a>
            </li>
          {/each}
        </ul>
      </section>
    {/each}
    {#if nextCursor}
      <div class="show-more">
        <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={loadMore} disabled={loadingMore}>
          {loadingMore ? 'Loading…' : 'Show more'}
        </button>
      </div>
    {/if}
  {/if}
</div>

<style>
  .events-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 1rem;
    font-size: 0.85rem;
  }

  .header-buttons {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
  }

  .upload-panel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
  }

  .upload-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.6rem;
    flex-wrap: wrap;
  }

  .upload-errors {
    margin: 0;
    padding-left: 1.1rem;
    font-size: 0.8rem;
    color: var(--color-error);
  }

  .upload-preview {
    overflow-x: auto;
  }

  .upload-preview table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.8rem;
  }

  .upload-preview th,
  .upload-preview td {
    text-align: left;
    padding: 0.3rem 0.6rem 0.3rem 0;
    border-bottom: 1px solid var(--color-border);
  }

  .upload-preview th {
    font-weight: 600;
    color: var(--color-text-muted);
  }

  .upload-more {
    font-size: 0.75rem;
    margin: 0.25rem 0 0;
  }

  .upload-actions {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .upload-fix-note {
    font-size: 0.78rem;
  }

  .upload-hint {
    font-size: 0.75rem;
    margin: 0;
  }

  .subscribe-panel {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
  }

  .role-prompt {
    font-size: 0.8rem;
    margin: -0.5rem 0 1rem;
  }

  /* Suggested events queue (docs/adr/026) */
  .suggested-section {
    margin-bottom: 1.5rem;
  }

  .suggested-title {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--color-text-muted);
    margin-bottom: 0.5rem;
  }

  .suggested-card {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.75rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    margin-bottom: 0.5rem;
  }

  .suggested-main {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }

  .suggested-event-title {
    font-size: 0.9rem;
    font-weight: 600;
  }

  .suggested-meta {
    font-size: 0.78rem;
  }

  .suggested-desc {
    font-size: 0.82rem;
    margin: 0.15rem 0;
    white-space: pre-wrap;
  }

  .suggested-actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .trust-offer {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.85rem;
  }

  .invite-aside {
    margin-left: auto;
  }

  .decline-form {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }


  .event-list {
    list-style: none;
    padding: 0;
  }

  .event-list li {
    border-bottom: 1px solid var(--color-border);
  }

  .event-list li:last-child {
    border-bottom: none;
  }

  .event-row {
    display: flex;
    gap: 0.75rem;
    align-items: flex-start;
    padding: 0.6rem 0.25rem;
    text-decoration: none;
    color: var(--color-text);
    border-radius: 4px;
    transition: background 100ms ease;
  }

  .event-row:hover {
    background: var(--color-overlay);
    text-decoration: none;
  }

  .community-note {
    font-size: 0.8rem;
    margin: 0 0 1rem;
  }

  .day + .day {
    margin-top: 1rem;
  }

  .day-heading {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    margin: 0 0 0.25rem;
    padding-bottom: 0.3rem;
    border-bottom: 1px solid var(--color-border);
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-text-muted);
  }

  .day-relative {
    color: var(--color-text);
  }

  .event-time {
    flex-shrink: 0;
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-primary);
    min-width: 4.5rem;
    padding-top: 0.1rem;
  }

  .show-more {
    display: flex;
    justify-content: center;
    margin-top: 1rem;
  }

  .event-info {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    min-width: 0;
  }

  .event-title {
    font-size: 0.9rem;
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .event-detail {
    font-size: 0.78rem;
    color: var(--color-text-muted);
  }

  /* Two things on one row at any width: which list, and the door to post
     with the menu beside it. The buttons keep their labels on one line and
     take the next row only when the two cannot share one, instead of each
     folding its own label in half. */
  .events-header {
    flex-wrap: wrap;
    gap: 0.5rem 0.75rem;
  }

  .header-buttons {
    margin-left: auto;
  }

  .header-buttons .lt-btn {
    white-space: nowrap;
  }

  /* Liquid Textile's menu (ltMenu), as on the patch profile's overflow. */
  .overflow-container {
    position: relative;
    display: inline-flex;
    --lt-z-menu: 60;
  }

  .overflow-trigger {
    display: flex;
    align-items: center;
    justify-content: center;
    min-width: var(--lt-target);
    min-height: var(--lt-target);
    padding: 0;
    color: var(--color-text-muted);
    background: none;
    border: none;
    border-radius: var(--radius);
    cursor: pointer;
  }

  .overflow-trigger:hover {
    color: var(--color-text);
    background: var(--color-overlay);
  }
</style>
