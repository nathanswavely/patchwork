<script>
  import { navigate } from '../stores/router.svelte.js';
  import EventTierChip from './EventTierChip.svelte';
  import MadeWithAI from './MadeWithAI.svelte';
  import { listAiValue } from '../lib/aiUse.js';
  import EventRowFacts from './EventRowFacts.svelte';
  import {
    formatEventDate as formatDate,
    formatEventTime as formatTime,
  } from '../lib/datetime.js';

  let { event } = $props();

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

<style>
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
</style>
