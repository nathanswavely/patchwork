<script>
  import { CalendarBlank, CalendarPlus, Check, MapPin, ArrowsClockwise, PencilSimple, ArrowSquareOut, Ticket } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { setPageMeta } from '../lib/pageMeta.js';
  import { isAdmin, getUser } from '../stores/auth.svelte.js';
  import { getMembershipRoles } from '../stores/memberships.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import EventLinks from '../components/EventLinks.svelte';
  import EventTierChip from '../components/EventTierChip.svelte';
  import MadeWithAI from '../components/MadeWithAI.svelte';
  import ReportButton from '../components/ReportButton.svelte';
  import ShareButton from '../components/ShareButton.svelte';
  import { formatEventDateLong as formatDate, formatEventTime as formatTime } from '../lib/datetime.js';
  import { describeRepeat } from '../lib/repeat.js';
  import { admissionLabel } from '../lib/admission.js';

  let { eventId = '' } = $props();

  let event = $state(null);
  let loading = $state(true);
  let error = $state('');

  // The event's own page out on the web (docs/adr/079), labelled by its
  // host so the row says where it goes before anyone clicks. A link the
  // browser can't parse is a link we don't render.
  let admission = $derived(admissionLabel(event?.admission));

  const eventLinkHost = $derived.by(() => {
    if (!event?.event_url) return '';
    try {
      const u = new URL(event.event_url);
      // Rendered as an href, so the scheme is checked here too and not
      // only at the write path — imported events get this straight from
      // a feed, and a feed is somebody else's input.
      if (u.protocol !== 'https:' && u.protocol !== 'http:') return '';
      return u.host.replace(/^www\./, '');
    } catch {
      return '';
    }
  });

  $effect(() => {
    loadEvent(eventId);
  });

  async function loadEvent(id) {
    loading = true;
    error = '';
    try {
      event = await api(`events/${id}`);
      if (id === eventId) setPageMeta({ title: event.title, description: event.description });
    } catch (e) {
      event = null;
      error = e.message || 'Event not found';
    } finally {
      loading = false;
    }
  }

  // Going (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
  // A private mark: the payload tells this viewer their own state and
  // nothing about anyone else's. The host side is sent `going`, a band,
  // and a number only from three up; nobody is ever sent names, so there
  // is nothing here that could draw a list. Offered to a signed-in reader
  // of a published event that has not ended, which is what the server
  // accepts.
  let goingBusy = $state(false);
  let eventOver = $derived(
    !!event && new Date(event.ends_at || event.starts_at).getTime() < Date.now()
  );
  let canMarkGoing = $derived(
    !!event && !!getUser() && event.status === 'active' && (!eventOver || event.viewer_going === true)
  );

  async function toggleGoing() {
    if (goingBusy) return;
    goingBusy = true;
    const next = !event.viewer_going;
    try {
      await api(`events/${event.id}/going`, { method: next ? 'PUT' : 'DELETE' });
      // Reload rather than patch the flag: a host who marks themselves
      // moves their own count, and the server is the one that says how.
      await loadEvent(event.id);
    } catch (e) {
      showToast(e.message || 'Could not save that', 'error');
    } finally {
      goingBusy = false;
    }
  }

  // An imported event's source is authoritative (docs/adr/031): no
  // Edit — the admins who manage the feed get Detach instead.
  let imported = $derived(!!event?.source_id);
  let canManage = $derived(
    !!event && (isAdmin() || getMembershipRoles().get(event.node_slug) === 'admin')
  );

  // Mirrors the backend check in UpdateEvent (docs/adr/026): admins of the
  // hosting patch and instance admins edit anything, and a creator edits
  // their own event as long as they still stand where they posted it — a
  // member of an active patch, or anyone whose event is still a submission
  // (pending, or on an unclaimed patch, where an edit re-enters review). A
  // suggestion adopted onto an active patch belongs to the patch, so its
  // outside submitter gets no Edit button that would only 403.
  let creatorRole = $derived(
    event ? getMembershipRoles().get(event.node_slug) : undefined
  );
  // Edit also reaches a co-host the owner granted edit rights to
  // (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md),
  // which the payload answers with the check UpdateEvent runs rather than
  // this page re-deriving it from links and memberships.
  let canEdit = $derived(
    !!event && !imported && (
      canManage
      || event.viewer_co_edits === true
      || (
        !!getUser() && event.created_by === getUser().id && (
          creatorRole === 'member'
          || event.status === 'pending_review'
          || event.node_status === 'unclaimed'
          // A trusted contributor the patch's own admins named edits what
          // they posted, while it is public
          // (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
          || (event.viewer_trusted === true && event.visibility === 'public')
        )
      )
    )
  );

  // One date of a repeating event
  // (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
  // The rule is changed and ended by the people who could edit every one
  // of its dates, which is the server's seriesEditable: an admin of the
  // patch or the member who made it, and on an unclaimed patch an instance
  // admin or the trusted contributor who made it. Narrower than canEdit on
  // purpose: an instance admin holding no role on a patch with admins of
  // its own edits a date, not the rule (docs/adr/115).
  let repeatLine = $derived(
    event?.repeat ? describeRepeat(event.repeat, event.starts_at, event.timezone) : ''
  );
  let canEditSeries = $derived.by(() => {
    if (!event?.series_id || !getUser()) return false;
    const mine = event.created_by === getUser().id;
    if (event.node_status === 'unclaimed') return isAdmin() || (mine && event.viewer_trusted);
    const role = getMembershipRoles().get(event.node_slug);
    return role === 'admin' || (mine && (role === 'member' || (event.viewer_trusted === true && event.visibility === 'public')));
  });

  // The suggester who lands here from "Your event was approved" has just
  // paid the review cost, which is the moment to say there is a way out of
  // it (decision 11 of the same record). Shown to the person who made the
  // event while they are still somebody whose events are reviewed.
  let showSkipReview = $derived(
    !!event && !!getUser() && event.created_by === getUser().id && !imported
      && !isAdmin() && event.viewer_trusted !== true
      && creatorRole !== 'member' && creatorRole !== 'admin'
  );

  async function endSeries() {
    try {
      const res = await api(`event-series/${event.series_id}`, { method: 'DELETE' });
      showToast(
        res.removed === 1
          ? 'Stopped repeating. 1 upcoming date was removed.'
          : `Stopped repeating. ${res.removed} upcoming dates were removed.`
      );
      navigate(event.node_slug ? `/patches/${event.node_slug}/events` : '/events');
    } catch (e) {
      showToast(e.message || 'Failed to end the repeating event', 'error');
    }
  }

  // Mirrors DeleteEvent: patch admins, instance admins, and the event's own
  // creator. Not a co-host with edit rights: deleting takes the event off
  // every co-host's calendar, and that stays with the patch that holds it.
  let canDelete = $derived(
    !!event && (canManage || (!!getUser() && event.created_by === getUser().id))
  );

  async function detachEvent() {
    try {
      await api(`events/${event.id}/detach`, { method: 'POST' });
      showToast('Detached. This is an ordinary event now.');
      await loadEvent(event.id);
    } catch (e) {
      showToast(e.message || 'Failed to detach event', 'error');
    }
  }

  // The cancelled mark: the event stays listed and says so
  // (docs/adr/2026-12-23-a-cancelled-event-stays-and-says-so.md). Anyone
  // who may edit this one event may make it or take it back, a co-host
  // with edit rights included.
  let canCancel = $derived(canEdit && event?.status === 'active');
  async function setCancelled(cancelled) {
    try {
      await api(`events/${event.id}`, { method: 'PATCH', body: { cancelled } });
      showToast(cancelled ? 'Marked cancelled' : 'No longer cancelled');
      await loadEvent(event.id);
    } catch (e) {
      showToast(e.message || 'Something went wrong. Please try again.', 'error');
    }
  }

  // Deleting mirrors the backend's DeleteEvent check: patch admins,
  // instance admins, and the event's own creator — removing your own
  // contribution is always free (docs/adr/026).
  async function deleteEvent() {
    try {
      await api(`events/${event.id}`, { method: 'DELETE' });
      showToast(event.status === 'pending_review' ? 'Submission withdrawn' : 'Event deleted');
      navigate('/events');
    } catch (e) {
      showToast(e.message || 'Failed to delete event', 'error');
    }
  }

  let timeLabel = $derived.by(() => {
    if (!event?.starts_at) return '';
    const start = `${formatDate(event.starts_at, event.timezone)} · ${formatTime(event.starts_at, event.timezone)}`;
    if (!event.ends_at) return start;
    const sameDay = event.starts_at.slice(0, 10) === event.ends_at.slice(0, 10);
    return sameDay
      ? `${start} – ${formatTime(event.ends_at, event.timezone)}`
      : `${start} – ${formatDate(event.ends_at, event.timezone)} · ${formatTime(event.ends_at, event.timezone)}`;
  });

  // Recurrence is no longer something an organizer can choose: the word
  // was stored, displayed, and never expanded — one row, one date, and an
  // ICS feed with no RRULE, so "Repeats weekly" promised a subscriber four
  // Tuesdays and handed them one. Rows that already carry a word keep it,
  // and this is where it is told the truth: the series is what the
  // organizer said, and this page is one date of it.
  const RECURRENCE_LABELS = {
    daily: 'The organizer says this repeats daily',
    weekly: 'The organizer says this repeats weekly',
    biweekly: 'The organizer says this repeats every two weeks',
    monthly: 'The organizer says this repeats monthly',
  };
</script>

<div class="event-detail">
  {#if loading}
    <p class="lt-muted state-msg">Loading event...</p>
  {:else if error || !event}
    <div class="state-msg">
      <h2>Event not found</h2>
      <p class="lt-muted">{error || "This event doesn't exist or was removed."}</p>
      <a href="/events" class="lt-btn lt-btn-secondary" onclick={(e) => { e.preventDefault(); navigate('/events'); }}>Back to Events</a>
    </div>
  {:else}
    <a href="/events" class="back-link" onclick={(e) => { e.preventDefault(); navigate('/events'); }}>&larr; All events</a>

    {#if event.status === 'pending_review'}
      <!-- Pending events are only visible to their submitter and reviewers
           (docs/adr/026), so this banner speaks to the submitter. -->
      <div class="review-banner">
        <strong>Awaiting review</strong>
        <span>
          The {event.node_status === 'unclaimed' ? 'quilt admins' : 'patch admins'}
          will look at this event before it appears on the calendar. Only you
          and the reviewers can see it for now.
        </span>
      </div>
    {/if}
    {#if showSkipReview}
      <p class="skip-review lt-muted">
        Add events here often?
        <a href="/patches/{event.node_slug}/contribute" onclick={(e) => { e.preventDefault(); navigate(`/patches/${event.node_slug}/contribute`); }}>Skip the review.</a>
      </p>
    {/if}

    {#if event.cancelled_at}
      <p class="cancelled-line"><span class="lt-pill lt-tone-error">Cancelled</span></p>
    {/if}
    <div class="lt-item detail-header" class:called-off={!!event.cancelled_at}>
      <h1 class="lt-item-main">{event.title}</h1>
      {#if canEdit || (imported && canManage)}
        <div class="lt-item-actions header-actions">
          {#if canEdit}
            <a
              href="/events/{event.id}/edit"
              class="lt-btn lt-btn-sm lt-btn-secondary edit-btn"
              onclick={(e) => { e.preventDefault(); navigate(`/events/${event.id}/edit`); }}
            >
              <PencilSimple size={13} weight="duotone" />
              {event.series_id ? 'Edit this date' : 'Edit'}
            </a>
          {/if}
          {#if canEditSeries}
            <a
              href="/events/{event.id}/edit?all=1"
              class="lt-btn lt-btn-sm lt-btn-secondary edit-btn"
              onclick={(e) => { e.preventDefault(); navigate(`/events/${event.id}/edit?all=1`); }}
            >
              <ArrowsClockwise size={13} weight="duotone" />
              Edit every date
            </a>
            <ConfirmAction
              label="Stop repeating"
              confirmLabel="Yes, remove the upcoming dates"
              variant="danger"
              onConfirm={endSeries}
            />
          {/if}
          {#if canCancel && event.cancelled_at}
            <button class="lt-btn lt-btn-sm lt-btn-secondary" onclick={() => setCancelled(false)}>
              Undo cancelled
            </button>
          {:else if canCancel}
            <ConfirmAction
              label="Mark cancelled"
              confirmLabel="Yes, mark it cancelled"
              onConfirm={() => setCancelled(true)}
            />
          {/if}
          {#if imported && canManage}
            <ConfirmAction
              label="Detach"
              confirmLabel="Yes, detach from the feed"
              onConfirm={detachEvent}
            />
          {/if}
          {#if canDelete}
            <ConfirmAction
              label={event.status === 'pending_review' ? 'Withdraw' : event.series_id ? 'Delete this date' : 'Delete'}
              confirmLabel={event.status === 'pending_review' ? 'Withdraw' : event.series_id ? 'Delete this date' : 'Delete'}
              variant="danger"
              onConfirm={deleteEvent}
            />
          {/if}
        </div>
      {/if}
    </div>

    {#if imported && canManage}
      <p class="imported-note lt-muted">
        This event comes from one of
        {#if event.node_slug}
          <a
            href="/patches/{event.node_slug}/settings/sources"
            onclick={(e) => { e.preventDefault(); navigate(`/patches/${event.node_slug}/settings/sources`); }}
          >this patch's event sources</a>{:else}this patch's event sources{/if}
        and updates with it. To change it, edit the source calendar, or
        detach it to make it an ordinary event.
      </p>
    {/if}

    <!-- The "Hosted by" line names the owner and every confirmed co-host
         as equals, so EventLinks draws it; the pills ride at its end. -->
    <EventLinks {event} onChanged={() => loadEvent(event.id)}>
      {#snippet trailing()}
        {#if event.node_status === 'unclaimed'}
          <span class="lt-pill">Community-submitted</span>
        {/if}
        <EventTierChip visibility={event.visibility} />
      {/snippet}
    </EventLinks>

    <div class="meta">
      <div class="meta-row">
        <CalendarBlank size={16} weight="duotone" />
        <span>{timeLabel}</span>
      </div>
      {#if event.location}
        <div class="meta-row">
          <MapPin size={16} weight="duotone" />
          <span>{event.location}</span>
        </div>
      {/if}
      {#if repeatLine}
        <div class="meta-row">
          <ArrowsClockwise size={16} weight="duotone" />
          <span>{repeatLine}</span>
        </div>
      {/if}
      {#if event.recurrence && RECURRENCE_LABELS[event.recurrence]}
        <div class="meta-row">
          <ArrowsClockwise size={16} weight="duotone" />
          <span>{RECURRENCE_LABELS[event.recurrence]}{' — only this date is on the calendar'}</span>
        </div>
      {/if}
      <!-- "Paid" sits beside the event's own page, which is
           usually where the tickets are. Said only when a person answered
           (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md). -->
      {#if eventLinkHost || admission}
        <div class="meta-row">
          {#if admission}
            <Ticket size={16} weight="duotone" />
            <span class="admission">{admission}</span>
          {:else}
            <ArrowSquareOut size={16} weight="duotone" />
          {/if}
          {#if admission && eventLinkHost}<span aria-hidden="true">{'·'}</span>{/if}
          {#if eventLinkHost}
            <a
              class="event-link"
              href={event.event_url}
              target="_blank"
              rel="noopener noreferrer nofollow"
            >Tickets &amp; details on {eventLinkHost}</a>
          {/if}
        </div>
      {/if}
    </div>

    <!-- The flyer, held wherever the patch keeps it (docs/adr/007). The
         browser fetches it directly; nothing here proxies bytes. `alt` is
         required at the form, so it is always something to read when the
         host stops serving the file. -->
    {#if event.image_url}
      <img class="event-image" src={event.image_url} alt={event.image_alt} loading="lazy" />
      {#if event.image_ai === 'generated'}
        <p class="ai-row"><MadeWithAI value={event.image_ai} image /></p>
      {/if}
    {/if}

    {#if event.description}
      {#if event.ai_use === 'generated'}
        <p class="ai-row"><MadeWithAI value={event.ai_use} /></p>
      {/if}
      <p class="description">{event.description}</p>
    {/if}

    <!-- One night, in your own calendar (docs/adr/093). Patchwork tells
         nobody an event is coming, so this and subscribing to the patch
         are the whole of how one reaches a person who asked for it. A
         plain href: the server sends the file as an attachment, and a
         download needs no script. Withheld while an event is still in the
         review queue, where the endpoint 404s and nothing exists to add. -->
    {#if event.status !== 'pending_review'}
      <div class="calendar-actions">
        {#if canMarkGoing}
          <button
            class="lt-btn lt-btn-sm {event.viewer_going ? 'lt-btn-primary' : 'lt-btn-secondary'}"
            aria-pressed={event.viewer_going === true}
            disabled={goingBusy}
            onclick={toggleGoing}
          >
            {#if event.viewer_going}<Check size={14} weight="bold" />{/if}
            {event.viewer_going ? 'Going' : "I'm going"}
          </button>
        {/if}
        <a class="lt-btn lt-btn-sm lt-btn-secondary" href="/api/v1/events/{event.id}/event.ics">
          <CalendarPlus size={14} weight="duotone" />
          Add to calendar
        </a>
        <ShareButton url="{window.location.origin}/events/{event.id}" name={event.title} />
      </div>
      {#if canMarkGoing}
        <p class="going-note lt-muted">
          {#if event.viewer_going}
            On your My Quilt events and calendar feed. Hosts see a count, never your name.
          {:else}
            Adds this to your My Quilt events and calendar feed. Hosts see a count, never your name.
          {/if}
        </p>
      {/if}
      <!-- The host side's count: the exact number, zero included. The
           field is absent from the payload for everyone else, which is
           why the test is for its presence and not its truthiness. -->
      {#if typeof event.going_count === 'number'}
        <p class="going-count">
          {#if event.going_count === 0}
            Nobody has said they are going yet.
          {:else if event.going_count === 1}
            1 person says they are going.
          {:else}
            {event.going_count} people say they are going.
          {/if}
          <span class="lt-muted">Only hosts see this number. Nobody sees names.</span>
        </p>
      {/if}
    {/if}

    <div class="report-row">
      <ReportButton entityType="event" entityId={event.id} entityName={event.title} />
    </div>
  {/if}
</div>

<style>
  .called-off h1 {
    text-decoration: line-through;
    color: var(--color-text-muted);
  }

  .cancelled-line {
    margin: 0 0 0.4rem;
  }

  .skip-review {
    margin: 0 0 0.75rem;
    font-size: 0.88rem;
  }

  .event-detail {
    max-width: var(--pw-measure);
    margin: 0 auto;
    /* Padding comes from SocialShell's .social-main container (issue #17). */
  }

  .state-msg {
    text-align: center;
    padding: 3rem 0;
  }

  .state-msg h2 {
    margin-bottom: 0.5rem;
  }

  .state-msg .lt-muted {
    margin-bottom: 1rem;
  }

  .back-link {
    display: inline-block;
    font-size: 0.85rem;
    color: var(--color-text-muted);
    margin-bottom: 1rem;
    text-decoration: none;
  }

  .back-link:hover {
    color: var(--color-primary);
  }

  /* Liquid Textile's .lt-item: the title keeps a readable measure, and
     when it and the actions do not fit on one line (a phone, or a Delete
     confirm opening) the actions wrap below it. Side by side they never
     shrank, so the confirm crushed the title to 69px and pushed Cancel off
     the screen. A heading, not a list row: no padding of its own. */
  .detail-header {
    align-items: flex-start;
    gap: 0.5rem 1rem;
    padding: 0;
  }

  .detail-header h1 {
    font-size: 1.5rem;
    font-weight: 700;
    margin-bottom: 0.25rem;
  }

  .calendar-actions {
    margin-top: 1rem;
  }

  .calendar-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .calendar-actions .lt-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
  }

  .going-note,
  .going-count {
    margin: 0.5rem 0 0;
    font-size: 0.85rem;
    max-width: 40rem;
  }

  .going-count span {
    display: block;
  }

  .edit-btn {
    flex-shrink: 0;
  }

  .ai-row {
    margin: 0.5rem 0 0;
  }

  .report-row {
    display: flex;
    justify-content: flex-end;
    margin-top: 1.5rem;
  }

  .imported-note {
    font-size: 0.8rem;
    margin-bottom: 0.75rem;
  }

  .review-banner {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
    border: 1px solid var(--color-border);
    border-left: 3px solid var(--color-primary);
    border-radius: var(--radius);
    background: var(--color-surface);
    font-size: 0.85rem;
  }

  .review-banner span {
    color: var(--color-text-muted);
  }

  .meta {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    margin-bottom: 1.25rem;
  }

  .meta-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
    color: var(--color-text);
  }

  .event-link {
    color: var(--color-primary);
    text-decoration: none;
    overflow-wrap: anywhere;
  }

  .event-link:hover {
    text-decoration: underline;
  }

  .meta-row :global(svg) {
    color: var(--color-primary);
    flex-shrink: 0;
  }

  .description {
    font-size: 0.92rem;
    line-height: 1.6;
    white-space: pre-wrap;
  }

  /* A flyer is whatever shape the patch uploaded somewhere else, so the
     height is unconstrained and the width is the measure. Nothing crops. */
  .event-image {
    display: block;
    width: 100%;
    height: auto;
    border-radius: var(--radius);
    margin: 1rem 0;
  }
</style>
