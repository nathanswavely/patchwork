<script>
  /**
   * Where this quilt keeps time (docs/adr/045, docs/adr/105): the timezone
   * override and the consent step when moving it changes what inheriting
   * events read as.
   */
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { isPlaceZone } from '../lib/datetime.js';

  let { initialTimezone, timezoneConfigured } = $props();

  // Where this quilt keeps time (docs/adr/045): the rung an event's zone
  // falls through to when neither the event nor its patch names one. Set
  // here as well as in patchwork.yaml because a wrong zone shows up as
  // every event being hours off, and that fix should not need a redeploy.
  let timezone = $state(untrack(() => initialTimezone));
  let savingTimezone = $state(false);

  // The question docs/adr/105 makes unavoidable here, the same one
  // docs/adr/101 made unavoidable on a patch: moving this zone changes what
  // every *inheriting* event on every patch says, and the people whose
  // events those are are not in this room. Two answers, both defensible,
  // neither a default.
  let zoneChoice = $state(null);
  let zoneSaving = $state('');

  // `isPlaceZone`, not Intl: Intl resolves EST happily, and EST is not a
  // place — it is an hour wrong from March to November, which is when a
  // choir rehearses (docs/adr/101). The server is the authority and refuses
  // it too; this is so a typo is visible where it was typed.
  function zoneIsKnown(tz) {
    if (!tz) return true; // empty clears the override
    return isPlaceZone(tz);
  }

  async function saveTimezone() {
    const tz = timezone.trim();
    if (!zoneIsKnown(tz)) {
      showToast('That is not a place this quilt can keep time in. Try America/New_York.', 'error');
      return;
    }
    savingTimezone = true;
    try {
      const saved = await api('admin/settings', { method: 'PATCH', body: { timezone: tz } });
      timezone = saved?.timezone || tz || timezoneConfigured;
      showToast(tz ? 'Timezone saved' : 'Timezone reset to the configured default', 'success');
    } catch (e) {
      if (e?.status === 409 && e?.data?.code === 'timezone_events_undecided') {
        zoneChoice = { ...e.data, timezone: tz };
        savingTimezone = false;
        return;
      }
      showToast(e.message || 'Failed to save', 'error');
    }
    savingTimezone = false;
  }

  async function resolveZoneChange(mode) {
    zoneSaving = mode;
    try {
      const saved = await api('admin/settings', {
        method: 'PATCH',
        body: { timezone: zoneChoice.timezone, timezone_events: mode },
      });
      const moved = saved?.timezone_change?.events_moved ?? 0;
      const affected = saved?.timezone_change?.events_affected ?? 0;
      timezone = saved?.timezone || zoneChoice.timezone || timezoneConfigured;
      showToast(
        mode === 'keep_clock'
          ? `Timezone saved. ${moved} event${moved === 1 ? '' : 's'} kept ${moved === 1 ? 'its' : 'their'} listed time.`
          : `Timezone saved. ${affected} event${affected === 1 ? '' : 's'} stayed put and now read in ${zoneChoice.to.replace(/_/g, ' ')}.`,
        'success'
      );
      zoneChoice = null;
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      zoneSaving = '';
    }
  }
</script>

<div class="settings-card">
  <label class="lt-label" for="quilt-timezone">Timezone</label>
  <input
    class="lt-field"
    id="quilt-timezone"
    type="text"
    bind:value={timezone}
    disabled={savingTimezone}
    placeholder={timezoneConfigured || 'America/New_York'}
  />
  <p class="section-desc">
    An IANA name, like America/New_York or Europe/Berlin.
    {#if timezoneConfigured}
      Clear it to go back to {timezoneConfigured.replace(/_/g, ' ')} from patchwork.yaml.
    {/if}
    {#if !zoneIsKnown(timezone.trim())}
      <span class="zone-invalid">Not a place this quilt can keep time in.</span>
    {/if}
  </p>
  <button class="lt-btn lt-btn-primary" onclick={saveTimezone} disabled={savingTimezone || !!zoneChoice}>
    {savingTimezone ? 'Saving...' : 'Save timezone'}
  </button>

  <!--
    The consent step (docs/adr/105). A patch that named its own zone is
    not here at all, which is the point: a community that said where it
    keeps time does not have its calendar moved by this box.
  -->
  {#if zoneChoice}
    <div class="zone-choice">
      <p class="zone-choice-lead">
        {zoneChoice.events_affected} event{zoneChoice.events_affected === 1 ? '' : 's'}
        {#if zoneChoice.patches_affected}
          across {zoneChoice.patches_affected} patch{zoneChoice.patches_affected === 1 ? '' : 'es'}
        {/if}
        inherit{zoneChoice.events_affected === 1 ? 's' : ''} this quilt's timezone.
        Moving from {zoneChoice.from.replace(/_/g, ' ')} to {zoneChoice.to.replace(/_/g, ' ')}
        changes what time {zoneChoice.events_affected === 1 ? 'it reads' : 'they read'} as.
      </p>
      <div class="zone-choice-actions">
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
      <p class="section-desc zone-choice-hint">
        Keeping listed times moves each event to the new zone, so 7pm stays 7pm.
        Leaving them where they are keeps the exact moment and changes the clock time shown.
        Patches with a timezone of their own, events with one, and events from
        a calendar feed are not touched.
      </p>
    </div>
  {/if}
</div>

<style>
  .settings-card {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .section-desc {
    font-size: 0.88rem;
    color: var(--color-text-muted);
    line-height: 1.5;
  }

  .zone-invalid {
    color: var(--color-error);
  }

  .zone-choice {
    margin-top: 1rem;
    padding: 0.875rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: 8px;
    background: var(--color-overlay);
  }

  .zone-choice-lead {
    margin: 0 0 0.75rem;
    font-size: 0.9rem;
  }

  .zone-choice-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .zone-choice-hint {
    margin-top: 0.75rem;
  }
</style>
