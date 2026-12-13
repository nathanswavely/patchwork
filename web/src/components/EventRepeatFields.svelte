<script>
  import { WEEK_ORDER, DAY_SHORT, DAY_NAMES } from '../lib/repeat.js';

  let {
    repeatChoice = $bindable(), repeatInterval = $bindable(), repeatDays = $bindable(), repeatUntil = $bindable(),
    repeatParts, repeatOptions, seriesId, startsAt, submitting,
  } = $props();

  function toggleRepeatDay(day) {
    repeatDays = repeatDays.includes(day) ? repeatDays.filter((d) => d !== day) : [...repeatDays, day];
  }
</script>

<div class="field">
  <label class="lt-label" for="event-repeat">Repeats</label>
  <select class="lt-field" id="event-repeat" bind:value={repeatChoice} disabled={submitting || !repeatParts}>
    {#each repeatOptions as option (option.id)}
      {#if option.id !== 'none' || !seriesId}
        <option value={option.id}>{option.label}</option>
      {/if}
    {/each}
  </select>
  {#if !repeatParts}
    <p class="lt-hint image-hint">Pick a start date to choose how this repeats.</p>
  {/if}
</div>

{#if repeatChoice !== 'none' && repeatParts}
  <div class="lt-field-row">
    <div class="field">
      <label class="lt-label" for="event-repeat-interval">Every</label>
      <select class="lt-field" id="event-repeat-interval" bind:value={repeatInterval} disabled={submitting}>
        {#each (repeatChoice === 'weekly' ? [1, 2, 3, 4] : [1, 2, 3, 4, 6, 12]) as n (n)}
          <option value={n}>{n === 1 ? (repeatChoice === 'weekly' ? 'Week' : 'Month') : `${n} ${repeatChoice === 'weekly' ? 'weeks' : 'months'}`}</option>
        {/each}
      </select>
    </div>
    <div class="field">
      <label class="lt-label" for="event-repeat-until">Last date</label>
      <input class="lt-field" id="event-repeat-until" type="date" bind:value={repeatUntil} min={startsAt.slice(0, 10)} disabled={submitting} />
    </div>
  </div>

  {#if repeatChoice === 'weekly'}
    <fieldset class="repeat-days">
      <legend class="lt-label">On</legend>
      <div class="repeat-day-row">
        {#each WEEK_ORDER as day (day)}
          <!-- The day the event starts on is always one of its
               days, so that box is stated rather than offered. -->
          <label class="repeat-day">
            <input
              type="checkbox"
              checked={day === repeatParts.weekday || repeatDays.includes(day)}
              disabled={submitting || day === repeatParts.weekday}
              onchange={() => toggleRepeatDay(day)}
              aria-label={DAY_NAMES[day]}
            />
            <span>{DAY_SHORT[day]}</span>
          </label>
        {/each}
      </div>
    </fieldset>
  {/if}

  <p class="lt-hint image-hint">
    Each date is added to the calendar as its own event, about three
    months ahead, and more are added as time passes. Leave the last
    date empty to keep going until you end it.
  </p>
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

  .repeat-days {
    border: none;
    padding: 0;
    margin: 0 0 0.75rem;
  }
  .repeat-day-row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem 0.9rem;
  }
  .repeat-day {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.9rem;
  }
</style>
