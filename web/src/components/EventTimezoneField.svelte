<script>
  import { sameZoneAsViewer, isPlaceZone } from '../lib/datetime.js';

  let { timezone = $bindable(), zoneOverridden = $bindable(), patchTimezone, submitting } = $props();

  // Whether a typed zone names a place this browser can resolve. Shared
  // with patch settings and matched by the server, which is the authority;
  // this is so a typo is visible before a save round trip rather than
  // after it. A fixed-offset name like EST is refused here too — see
  // isPlaceZone.
  const isValidZone = isPlaceZone;
</script>

<!--
  The zone the boxes above are written in. Said out loud only when
  the editor is somewhere else, because an organizer posting a show
  at their own venue in their own city is not doing a conversion and
  does not need to be told about one (docs/adr/045).
-->
{#if timezone && !sameZoneAsViewer(timezone)}
  <p class="zone-note lt-muted">
    Times are in {timezone.replace(/_/g, ' ')}{zoneOverridden ? '' : ", this patch's timezone"}.
  </p>
{/if}

<div class="field">
  {#if zoneOverridden}
    <label class="lt-label" for="event-timezone">Timezone</label>
    <input
      class="lt-field"
      id="event-timezone"
      type="text"
      bind:value={timezone}
      disabled={submitting}
      placeholder={patchTimezone || 'America/New_York'}
    />
    <p class="lt-muted">
      An IANA name. Clear it to go back to
      {patchTimezone ? patchTimezone.replace(/_/g, ' ') : "the patch's timezone"}.
      {#if timezone && !isValidZone(timezone)}
        <span class="zone-invalid">Not a place this quilt keeps time in. Try America/New_York.</span>
      {/if}
    </p>
  {:else}
    <button type="button" class="link-button" onclick={() => (zoneOverridden = true)} disabled={submitting}>
      This event is in a different timezone
    </button>
  {/if}
</div>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex: 1;
  }

  .zone-note {
    margin: -0.25rem 0 0.75rem;
    font-size: 0.9rem;
  }
  .zone-invalid {
    color: var(--color-error);
  }
  .link-button {
    background: none;
    border: none;
    padding: 0;
    font: inherit;
    font-size: 0.9rem;
    color: var(--color-primary);
    cursor: pointer;
    text-decoration: underline;
  }
  .link-button:disabled {
    cursor: default;
    opacity: 0.6;
  }
</style>
