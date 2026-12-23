<script>
  // The quiet facts an event row may state about itself, wherever a list
  // draws one. Each is said only when the server stated it: a row never
  // guesses.
  //
  // Repeats: only a date that still follows a rule a patch wrote carries
  // `repeats` (docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md). An
  // imported event and a date taken out of its series carry nothing.
  //
  // Paid is not one of them: an event says it is paid on its own page and
  // nowhere a list draws it (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
  //
  // Cancelled: the row stays in every list and says so
  // (docs/adr/2026-12-23-a-cancelled-event-stays-and-says-so.md).
  import { repeatsLabel } from '../lib/repeat.js';

  let { event } = $props();

  let repeats = $derived(repeatsLabel(event?.repeats));
</script>

{#if event?.cancelled_at}
  <span class="lt-pill lt-tone-error">Cancelled</span>
{/if}
{#if repeats}
  <span class="lt-pill lt-tone-muted">{repeats}</span>
{/if}
