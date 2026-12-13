<script>
  let { location = $bindable(), eventUrl = $bindable(), paidEvent = $bindable(), imported, submitting } = $props();
</script>

<div class="field">
  <label class="lt-label" for="location">Location</label>
  <input class="lt-field" id="location" type="text" bind:value={location} placeholder="Where is this happening?" disabled={submitting} />
</div>

<!-- Where the event already lives on the web: tickets, the venue's
     own listing, the RSVP form. Events pulled from a calendar feed
     fill this in from the feed (docs/adr/079). -->
<div class="field">
  <label class="lt-label" for="event-url">Event page</label>
  <input class="lt-field" id="event-url" type="url" bind:value={eventUrl} disabled={submitting} placeholder="https://..." />
  <p class="lt-hint image-hint">
    Where to buy tickets or read more, if this event has a page
    somewhere else.
  </p>
</div>

<!-- Not asked of an imported event: nobody here wrote it, and the
     importer never answers for it. -->
{#if !imported}
  <div class="field">
    <label class="lt-check">
      <input type="checkbox" bind:checked={paidEvent} disabled={submitting} />
      <span>Paid event</span>
    </label>
  </div>
{/if}

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex: 1;
  }

  .image-hint {
    margin: 0.3rem 0 0;
  }
</style>
