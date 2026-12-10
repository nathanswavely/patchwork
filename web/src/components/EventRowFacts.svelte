<script>
  // The quiet facts an event row may state about itself, wherever a list
  // draws one. Each is said only when the server stated it: a row never
  // guesses.
  //
  // Repeats: only a date that still follows a rule a patch wrote carries
  // `repeats` (docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md). An
  // imported event and a date taken out of its series carry nothing.
  //
  // Paid: only when a person said so. An imported event never
  // says (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
  import { repeatsLabel } from '../lib/repeat.js';
  import { admissionLabel } from '../lib/admission.js';

  let { event } = $props();

  let repeats = $derived(repeatsLabel(event?.repeats));
  let admission = $derived(admissionLabel(event?.admission));
</script>

{#if admission}
  <span class="lt-pill lt-tone-muted">{admission}</span>
{/if}
{#if repeats}
  <span class="lt-pill lt-tone-muted">{repeats}</span>
{/if}
