<script>
  import { navigate } from '../stores/router.svelte.js';
  import EventTierChip from './EventTierChip.svelte';
  import MadeWithAI from './MadeWithAI.svelte';
  import { listAiValue } from '../lib/aiUse.js';
  import EventRowFacts from './EventRowFacts.svelte';
  import { eventDateParts, formatEventTime as formatTime } from '../lib/datetime.js';

  let { event } = $props();

  let date = $derived(eventDateParts(event.starts_at, event.timezone));

  // Co-hosts sit on the patch's own line and never add one: two are named
  // and a count stands for the rest. The event page names them all.
  const NAMED_CO_HOSTS = 2;
  let coHosts = $derived(Array.isArray(event.co_hosts) ? event.co_hosts : []);
  let namedCoHosts = $derived(coHosts.slice(0, NAMED_CO_HOSTS));
  let moreCoHosts = $derived(coHosts.length - namedCoHosts.length);

  let remoteTarget = $derived(event._source
    ? `/quilts/${event._source.replace(/^https?:\/\//, '')}/patches/${event.node_slug}` : null);
</script>

<a
  href={remoteTarget || `/events/${event.id}`}
  class="event-row"
  onclick={(e) => {
    e.preventDefault();
    navigate(remoteTarget || `/events/${event.id}`);
  }}
>
  <div class="event-date-col">
    <!-- A calendar square: the weekday, the day, the month. -->
    {#if date}
      <span class="event-date-tile">
        <span class="event-date-weekday">{date.weekday}</span>
        <span class="event-date-day">{date.day}</span>
        <span class="event-date-month">{date.month}</span>
      </span>
    {/if}
    <span class="event-time-label">{formatTime(event.starts_at, event.timezone)}</span>
  </div>
  <div class="event-info">
    <div class="event-title">
      <span class:called-off={!!event.cancelled_at}>{event.title}</span>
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
        <span class="event-hosts">{event.node_name}{#each namedCoHosts as h (h.slug)}<span class="event-host-sep">{' · '}</span>{h.name}{/each}</span>
        {#if moreCoHosts > 0}
          <span class="event-source-chip" aria-label="and {moreCoHosts} more">+{moreCoHosts}</span>
        {/if}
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

<style>
  .called-off {
    text-decoration: line-through;
    color: var(--color-text-muted);
  }

  .event-source-chip {
    flex-shrink: 0;
    font-size: 0.68rem;
    font-weight: 700;
    padding: 0 7px;
    border-radius: 999px;
    border: 1px solid var(--color-border);
    color: var(--color-text-muted);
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
    align-items: center;
    gap: 3px;
    width: 3.25rem;
    flex-shrink: 0;
  }

  /* Wider than it is tall, so it reads as a square and not a ticket. */
  .event-date-tile {
    display: flex;
    flex-direction: column;
    align-items: center;
    width: 100%;
    padding: 3px 0;
    border: 1px solid var(--color-border);
    border-radius: 8px;
    background: var(--color-surface);
    line-height: 1.15;
  }

  .event-date-weekday,
  .event-date-month {
    font-size: 0.6rem;
    font-weight: 700;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    white-space: nowrap;
  }

  .event-date-weekday {
    color: var(--color-primary);
  }

  .event-date-day {
    font-size: 1.1rem;
    font-weight: 700;
    line-height: 1.1;
  }

  .event-date-month {
    color: var(--color-text-muted);
  }

  .event-time-label {
    font-size: 0.72rem;
    color: var(--color-text-muted);
    /* A reader in another zone gets the zone too; it takes a second line. */
    text-align: center;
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
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  /* One line however many hosts: long names are cut off, the count is not. */
  .event-hosts {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .event-host-sep {
    color: var(--color-text-muted);
  }
</style>
