<script>
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { isPlaceZone } from '../lib/datetime.js';
  import InlineEdit from './InlineEdit.svelte';
  import LocationsEditor from './LocationsEditor.svelte';

  let { slug, node, isPatchAdmin, onSaveField, onChanged } = $props();

  // Where the Location section's map picker starts, and the quilt's zone,
  // so this patch's empty timezone field can say what leaving it empty
  // means rather than just looking unset.
  let mapCenter = $state(null);
  let instanceTimezone = $state('');

  // Center the empty picker on the instance's configured area, the same
  // origin the discovery map uses.
  $effect(() => {
    if (mapCenter) return;
    api('instance')
      .then((inst) => {
        if (inst?.geography) {
          mapCenter = { lat: inst.geography.latitude, lng: inst.geography.longitude };
          instanceTimezone = inst.geography.timezone || '';
        }
      })
      .catch(() => {});
  });

  // Changing this patch's zone changes what time its events say
  // (docs/adr/067: the stored instant and the wall clock it reads as are
  // different things). The events that inherit the patch's zone do not
  // move; their readings do — four rehearsals typed as 7pm start saying
  // 2pm. The server refuses to guess which was meant and answers 409 with
  // the count, and this is the question it asks.
  let zoneChoice = $state(null);
  let zoneSaving = $state('');

  // Checked before the round trip so a typo is visible where it was typed.
  // The server validates too and is the authority; a zone it cannot resolve
  // would silently hand every event in this patch the quilt's clock instead.
  // A fixed-offset name like EST is refused as well — it is not a place,
  // and it is an hour wrong for half the year.
  async function saveTimezone(newValue) {
    const tz = (newValue || '').trim();
    if (tz && !isPlaceZone(tz)) {
      showToast('That is not a place this quilt keeps time in. Try America/New_York.', 'error');
      return;
    }
    try {
      await onSaveField('timezone', tz);
    } catch (e) {
      if (e?.status === 409 && e?.data?.code === 'timezone_events_undecided') {
        zoneChoice = { ...e.data, timezone: tz };
        return;
      }
      showToast(e.message || 'Failed to save the timezone', 'error');
    }
  }

  async function resolveZoneChange(mode) {
    zoneSaving = mode;
    try {
      const result = await api(`nodes/${slug}`, {
        method: 'PATCH',
        body: { timezone: zoneChoice.timezone, timezone_events: mode },
      });
      const moved = result?.timezone_change?.events_moved ?? 0;
      const affected = result?.timezone_change?.events_affected ?? 0;
      showToast(
        mode === 'keep_clock'
          ? `Timezone saved. ${moved} event${moved === 1 ? '' : 's'} kept ${moved === 1 ? 'its' : 'their'} listed time.`
          : `Timezone saved. ${affected} event${affected === 1 ? '' : 's'} stayed put and now read in ${zoneChoice.to.replace(/_/g, ' ')}.`,
        'success'
      );
      zoneChoice = null;
      onChanged();
    } catch (e) {
      showToast(e.message || 'Failed to save the timezone', 'error');
    } finally {
      zoneSaving = '';
    }
  }
</script>

<!-- Location: the address, the clock it keeps, and the marker on the map,
     together because they all say where this patch is — in three different
     units. Each stays its own field: an address never implies a map
     position, and a pin is a position where a zone is what its clock
     reads (docs/adr/045). -->
<div class="links-section location-section">
  <div class="links-header">
    <span class="links-label">Location</span>
  </div>
  <!-- One list of equals
       (docs/adr/2026-12-12-no-location-is-the-main-one.md). Only the
       patch's own admins keep the list; anyone else who reaches this page
       edits the one location an unclaimed patch has. -->
  <LocationsEditor {slug} {node} whole={isPatchAdmin} {mapCenter} {onChanged} />

  <!--
    Where this patch keeps time (docs/adr/045). Next to the address because
    it is the same claim in the units a clock uses, and separate from the
    map marker for the same reason the address is: a pin is a position, a
    zone is what its clock reads.

    Every event this patch hosts inherits it, and a calendar feed the patch
    attaches is read in it — so a blank here is not neutral, it means the
    quilt's zone.
  -->
  <InlineEdit
    label="Timezone"
    value={node?.timezone || ''}
    type="text"
    onSave={(v) => saveTimezone(v)}
    placeholder={instanceTimezone || 'e.g. America/New_York'}
  />
  <p class="lt-hint field-hint">
    An IANA place name. Leave it empty to follow the quilt{instanceTimezone
      ? `, which keeps time in ${instanceTimezone.replace(/_/g, ' ')}`
      : ''}.
  </p>

  <!--
    The question docs/adr/067 makes unavoidable. Two answers, both
    defensible, neither a default: re-anchoring rewrites stored instants
    and leaving them alone rewrites every reading. Whichever is chosen,
    the toast says what happened and to how many.
  -->
  {#if zoneChoice}
    <div class="zone-choice">
      <p class="zone-choice-lead">
        {zoneChoice.events_affected} event{zoneChoice.events_affected === 1 ? '' : 's'}
        follow{zoneChoice.events_affected === 1 ? 's' : ''} this patch's timezone.
        Moving from {zoneChoice.from.replace(/_/g, ' ')} to {zoneChoice.to.replace(/_/g, ' ')}
        changes what time {zoneChoice.events_affected === 1 ? 'it reads' : 'they read'} as.
      </p>
      <div class="lt-actions zone-choice-actions">
        <button
          type="button"
          class="lt-btn lt-btn-primary"
          disabled={!!zoneSaving}
          onclick={() => resolveZoneChange('keep_clock')}
        >{zoneSaving === 'keep_clock'
            ? 'Moving...'
            : zoneChoice.events_affected === 1
              ? 'Keep the listed time'
              : 'Keep the listed times'}</button>
        <button
          type="button"
          class="lt-btn lt-btn-secondary"
          disabled={!!zoneSaving}
          onclick={() => resolveZoneChange('keep_instant')}
        >{zoneSaving === 'keep_instant'
            ? 'Saving...'
            : zoneChoice.events_affected === 1
              ? 'Leave the event where it is'
              : 'Leave the events where they are'}</button>
        <button
          type="button"
          class="lt-btn lt-btn-secondary"
          disabled={!!zoneSaving}
          onclick={() => (zoneChoice = null)}
        >Cancel</button>
      </div>
      <p class="lt-muted zone-choice-hint">
        Keeping listed times moves each event to the new zone, so 7pm stays 7pm.
        Leaving them where they are keeps the exact moment and changes the clock time shown.
        Events with a timezone of their own, and events from a calendar feed, are not touched.
      </p>
    </div>
  {/if}
</div>

<style>
  .links-section {
    padding: 0.6rem 0;
    border-top: 1px solid var(--color-border);
  }

  .links-header {
    margin-bottom: 0.4rem;
  }

  .links-label {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--color-text-muted);
  }

  .field-hint {
    margin: -0.5rem 0 1rem;
  }

  .zone-choice {
    margin: -0.5rem 0 1.25rem;
    padding: 0.85rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: 4px;
    background: var(--color-surface);
  }

  .zone-choice-lead {
    margin: 0 0 0.75rem;
    font-size: 0.95rem;
  }

  .zone-choice-hint {
    margin: 0.75rem 0 0;
    font-size: 0.85rem;
  }

  /* The address, timezone and map marker are sub-fields of one Location
     section, so their labels step down from the section's own. */
  .location-section :global(.lt-inline-edit) {
    padding: 0.4rem 0;
    border-top: none;
  }

  .location-section :global(.lt-inline-edit-head > .lt-eyebrow) {
    font-size: 0.82rem;
    font-weight: 500;
    text-transform: none;
    letter-spacing: normal;
    color: var(--color-text-muted);
  }

  /* The field after the section gets the same rule the fields draw between
     themselves; without it the section just runs into Website. */
  .location-section + :global(.lt-inline-edit) {
    border-top: 1px solid var(--color-border);
  }

  .location-section .field-hint {
    margin: -0.25rem 0 0.75rem;
  }
</style>
