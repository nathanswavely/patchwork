<script>
  import { navigate } from '../stores/router.svelte.js';
  import VocabLabel from './VocabLabel.svelte';

  let { eventId, isEdit, seriesId, fromDate, dateOfSeries, lockSlug, hostingPatch, error, willReview, trustAsk } = $props();
</script>

<!-- The heading follows who is posting, not which door they came in
     through (docs/adr/026): a member or admin of the patch posts
     directly, and only an outsider's event is held for review. Both
     reach this form from the patch page, and an admin whose own form
     said "will be reviewed" was reading somebody else's sentence.
     `willReview` is false until the locked patch has loaded, so the
     heading waits for it rather than flipping mid-load. -->
{#if seriesId && fromDate}
  <h1>Edit this date and later ones</h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">
    Changes here apply from this date on. Earlier dates, and any date
    that was edited on its own, stay as they are.
    <a
      href="/events/{eventId}/edit?all=1"
      onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=1`, { force: true }); }}
    >Edit every date instead</a>
  </p>
{:else if seriesId}
  <h1>Edit every date</h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">
    Changes here apply to every upcoming date of this repeating event.
    Dates that already happened, and any date that was edited on its
    own, stay as they are.
    <a
      href="/events/{eventId}/edit?all=from"
      onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=from`, { force: true }); }}
    >Edit only this date and later ones</a>
  </p>
{:else if isEdit}
  <h1>Edit <VocabLabel term="event" /></h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">Update your event details.</p>
  {#if dateOfSeries}
    <p class="series-note">
      This is one date of a repeating event. Saving here changes this
      date only, and it will no longer change with the others.
      <a
        href="/events/{eventId}/edit?all=1"
        onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=1`, { force: true }); }}
      >Edit every date instead</a>
      {' or '}
      <a
        href="/events/{eventId}/edit?all=from"
        onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=from`, { force: true }); }}
      >this date and later ones</a>
    </p>
  {/if}
{:else if lockSlug && !hostingPatch && !error}
  <h1>New <VocabLabel term="event" /></h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">Loading patch...</p>
{:else if lockSlug && willReview}
  <h1>Suggest an <VocabLabel term="event" /></h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">
    Suggest an event{hostingPatch ? ` for ${hostingPatch.name}` : ''}. It will be reviewed before it appears.
  </p>
  {@render trustAsk()}
{:else if lockSlug}
  <h1>Create <VocabLabel term="event" /></h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">
    Add an event for {hostingPatch?.name || 'this patch'}. It appears as soon as you save it.
  </p>
{:else}
  <h1>Create <VocabLabel term="event" /></h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">Schedule a new event for your community.</p>
{/if}

<style>
  h1 {
    margin-bottom: 0.25rem;
  }

  .series-note {
    margin: -0.75rem 0 1.5rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    font-size: 0.9rem;
  }
</style>
