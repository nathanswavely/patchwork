<script>
  // One kind of help on "Lend a hand", for the person looking at it
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 4): what it is, its "Before you lend a hand" text, its
  // questions and the patch's areas, and once they have asked, where each
  // area stands.
  //
  // Every write is the whole ask (volunteerBody): each area ticked, an
  // answer for every question, and `paused`. An area left out is removed,
  // so a save never sends half of what the card shows. Pausing sends what
  // is stored, not what is typed, so it saves nothing by the way.
  //
  // Stored text is shown as text. The guidelines keep their line breaks
  // through CSS and are never read as HTML.
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import ConfirmAction from './ConfirmAction.svelte';
  import {
    mineFromPayload, volunteerDraft, volunteerBody, volunteerProblem, sameAsk, standing, statusWord,
    MAX_ANSWER,
  } from '../lib/helpVolunteer.js';

  let { slug = '', kind, areas = [], mine = null, onSaved = () => {} } = $props();

  let draft = $state(volunteerDraft(untrack(() => kind), untrack(() => mine)));
  let saving = $state(false);
  // A problem is said once the person has tried to send, not on arrival.
  let tried = $state(false);

  let problem = $derived(volunteerProblem(kind, draft, areas));
  let changed = $derived(!mine || !sameAsk(kind, draft, mine, areas));
  // Where the patch keeps areas, each area's standing is said on its own
  // row beside its tick, so an area reads as one line. A patch with none
  // has one answer and it is said above the form.
  let rows = $derived(mine && areas.length === 0 ? standing(mine, areas) : []);
  let statusByArea = $derived(new Map((mine?.areas || []).map((a) => [a.area_id, a.status])));

  function toggleArea(id, on) {
    draft.area_ids = on ? [...draft.area_ids, id] : draft.area_ids.filter((a) => a !== id);
  }

  async function put(body) {
    saving = true;
    try {
      const saved = mineFromPayload(await api(`nodes/${slug}/help/kinds/${kind.id}/volunteer`, {
        method: 'PUT',
        body,
      }));
      draft = volunteerDraft(kind, saved);
      tried = false;
      onSaved(saved);
      return true;
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
      return false;
    } finally {
      saving = false;
    }
  }

  async function send() {
    tried = true;
    if (saving || problem || !changed) return;
    const asking = !mine;
    if (await put(volunteerBody(kind, draft, areas, mine?.paused === true))) {
      showToast(asking ? 'Sent' : 'Saved', 'success');
    }
  }

  async function setPaused(paused) {
    if (saving || !mine) return;
    if (await put(volunteerBody(kind, volunteerDraft(kind, mine), areas, paused))) {
      showToast(paused ? 'Paused' : 'Resumed', 'success');
    }
  }

  async function stepBack() {
    try {
      await api(`nodes/${slug}/help/kinds/${kind.id}/volunteer`, { method: 'DELETE' });
      draft = volunteerDraft(kind, null);
      tried = false;
      onSaved(null);
      showToast('Done', 'success');
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
    }
  }
</script>

<article class="lt-card volunteer-card">
  <h2 class="kind-name">
    {kind.name}{#if mine?.paused}{' '}<span class="lt-tag">Paused</span>{/if}
  </h2>

  {#if kind.description}
    <p class="text">{kind.description}</p>
  {/if}

  {#if kind.guidelines_volunteer}
    <h3 class="part-title">Before you lend a hand</h3>
    <p class="text">{kind.guidelines_volunteer}</p>
  {/if}

  {#if rows.length > 0}
    <ul class="standing">
      {#each rows as row}
        <li>{#if row.name}<span class="area-name">{row.name}</span>{' '}{/if}<span class="lt-muted">{row.word}</span></li>
      {/each}
    </ul>
  {/if}

  <form class="ask" onsubmit={(e) => { e.preventDefault(); send(); }}>
    {#if areas.length > 0}
      <fieldset class="areas">
        <legend class="part-title">Areas</legend>
        {#each areas as area (area.id)}
          <label class="lt-check">
            <input
              type="checkbox"
              checked={draft.area_ids.includes(area.id)}
              onchange={(e) => toggleArea(area.id, e.currentTarget.checked)}
            />
            {area.name}{#if statusByArea.has(area.id)}{' '}<span class="lt-muted area-status">{statusWord(statusByArea.get(area.id))}</span>{/if}
          </label>
        {/each}
      </fieldset>
    {/if}

    {#each kind.questions as question (question.id)}
      <label class="lt-label">
        <span>{question.prompt}{#if question.required}{' '}<span class="lt-muted">(required)</span>{/if}</span>
        <textarea
          class="lt-field"
          rows="2"
          maxlength={MAX_ANSWER}
          bind:value={draft.answers[question.id]}
        ></textarea>
      </label>
    {/each}

    {#if tried && problem}
      <p class="lt-error-text note">{problem}</p>
    {/if}

    <div class="lt-actions">
      {#if mine}
        <button type="submit" class="lt-btn lt-btn-primary lt-btn-sm" disabled={saving || !changed}>
          {saving ? 'Saving...' : 'Save'}
        </button>
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" disabled={saving} onclick={() => setPaused(!mine.paused)}>
          {mine.paused ? 'Resume' : 'Pause'}
        </button>
        <ConfirmAction
          label="Step back"
          confirmLabel="Step back"
          variant="danger"
          disabled={saving}
          onConfirm={stepBack}
        />
      {:else}
        <button type="submit" class="lt-btn lt-btn-primary lt-btn-sm" disabled={saving}>
          {saving ? 'Sending...' : 'Lend a hand'}
        </button>
      {/if}
    </div>
  </form>
</article>

<style>
  .volunteer-card {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .kind-name { font-size: 1.05rem; margin: 0; overflow-wrap: anywhere; }
  .part-title { font-size: 0.92rem; font-weight: 600; margin: 0.4rem 0 0; padding: 0; }

  /* Plain text with its line breaks, as it was typed. */
  .text { margin: 0; white-space: pre-line; overflow-wrap: anywhere; }

  .standing {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem 1rem;
    font-size: 0.9rem;
  }

  .area-name { font-weight: 500; }
  .area-status { font-size: 0.9rem; }

  .ask {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .areas {
    border: 0;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .note { font-size: 0.85rem; margin: 0; }
</style>
