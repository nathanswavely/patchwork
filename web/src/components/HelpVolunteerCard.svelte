<script>
  // One kind of help on "Lend a hand", for the person looking at it
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 4): what it is, its "Before you lend a hand" text, its
  // questions and the patch's areas, and once they have asked, where each
  // area stands.
  //
  // Every write is the whole ask (volunteerBody): each area ticked, an
  // answer for every question, and the listing choice. An area left out is
  // removed, so a save never sends half of what the card shows; a declined
  // one stays declined either way, and is shown as a line with the day it
  // may be asked for again rather than a box. Pausing is its own request
  // and saves nothing by the way.
  //
  // Somebody who is not a member chooses here how the membership a yes
  // makes is listed: the join sheet's choice, in the join sheet's words.
  //
  // A closed ask (a kind that no longer takes them), and any ask on a patch
  // that has moved, shows where it stands and offers only Pause and Step
  // back, which the server allows there; nothing can be asked anew.
  //
  // Where the patch keeps no areas every save names the ask's one row, so a
  // declined row waits again only by "Ask again", once its wait is over.
  //
  // Stored text is shown as text. The guidelines keep their line breaks
  // through CSS and are never read as HTML.
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { getUser } from '../stores/auth.svelte.js';
  import ConfirmAction from './ConfirmAction.svelte';
  import HelpContactField from './HelpContactField.svelte';
  import {
    mineFromPayload, volunteerDraft, volunteerBody, volunteerProblem, sameAsk, standing,
    waitingToAskAgain, askAgainOffered, listingNote, MAX_ANSWER,
  } from '../lib/helpVolunteer.js';

  let {
    slug = '',
    kind,
    areas = [],
    mine = null,
    member = false,
    moved = false,
    publicMemberList = '',
    onSaved = () => {},
  } = $props();

  let draft = $state(volunteerDraft(untrack(() => kind), untrack(() => mine)));
  // Listed unless the person says otherwise, as on the join sheet.
  let listed = $state(untrack(() => mine?.visible) !== false);
  let saving = $state(false);
  // A problem is said once the person has tried to send, not on arrival.
  let tried = $state(false);

  let closed = $derived(mine?.closed === true);
  let frozen = $derived(closed || moved);
  let offerAskAgain = $derived(!frozen && askAgainOffered(mine, areas));
  let problem = $derived(volunteerProblem(kind, draft, areas, mine));
  let listingChanged = $derived(!member && mine && (mine.visible !== false) !== listed);
  let changed = $derived(!mine || listingChanged || !sameAsk(kind, draft, mine, areas));
  // Each area is one line: its tick and where it stands, or for a declined
  // one that may not be asked for yet, its name, the word and the day. The
  // list above the form is for an ask with no form under it (a closed one)
  // and for a patch that keeps no areas, which has one answer.
  let all = $derived(mine ? standing(mine, areas) : []);
  let byName = $derived(new Map(all.map((r) => [r.name, r])));
  // Under a form that lists the areas, only what has no row of its own
  // there is said above it: an approval from before the patch kept areas,
  // and an area the page does not list.
  let listedNames = $derived(new Set(areas.map((a) => a.name)));
  let rows = $derived(frozen || areas.length === 0 ? all : all.filter((r) => !listedNames.has(r.name)));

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
    if (await put(volunteerBody(kind, draft, areas, member ? null : listed))) {
      showToast(asking ? 'Sent' : 'Saved', 'success');
    }
  }

  async function askAgain() {
    if (saving) return;
    if (await put(volunteerBody(kind, draft, areas, member ? null : listed, true))) {
      showToast('Sent', 'success');
    }
  }

  async function setPaused(paused) {
    if (saving || !mine) return;
    saving = true;
    try {
      const saved = mineFromPayload(await api(`nodes/${slug}/help/kinds/${kind.id}/volunteer/pause`, {
        method: 'POST',
        body: { paused },
      }));
      onSaved(saved);
      showToast(paused ? 'Paused' : 'Resumed', 'success');
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
    } finally {
      saving = false;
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

  {#if !frozen && kind.description}
    <p class="text">{kind.description}</p>
  {/if}

  {#if !frozen && kind.guidelines_volunteer}
    <h3 class="part-title">Before you lend a hand</h3>
    <p class="text">{kind.guidelines_volunteer}</p>
  {/if}

  {#if rows.length > 0}
    <ul class="standing">
      {#each rows as row}
        <li>{#if row.name}<span class="area-name">{row.name}</span>{' '}{/if}<span class="lt-muted">{row.word}{#if row.again}{', ask again after '}{row.again}{/if}</span></li>
      {/each}
    </ul>
  {/if}

  {#if frozen}
    {#if closed}
      <p class="lt-muted note">Not taking volunteers now.</p>
    {/if}
    <div class="lt-actions">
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
    </div>
  {:else}
  <form class="ask" onsubmit={(e) => { e.preventDefault(); send(); }}>
    {#if areas.length > 0}
      <fieldset class="areas">
        <legend class="part-title">Areas</legend>
        {#each areas as area (area.id)}
          {@const stands = byName.get(area.name)}
          {#if waitingToAskAgain(mine, area.id)}
            <p class="area-line">{area.name}{' '}<span class="lt-muted area-status">{stands?.word}{#if stands?.again}{', ask again after '}{stands.again}{/if}</span></p>
          {:else}
          <label class="lt-check">
            <input
              type="checkbox"
              checked={draft.area_ids.includes(area.id)}
              onchange={(e) => toggleArea(area.id, e.currentTarget.checked)}
            />
            {area.name}{#if stands}{' '}<span class="lt-muted area-status">{stands.word}</span>{/if}
          </label>
          {/if}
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

    <HelpContactField
      label="How to reach you"
      email={getUser()?.email || ''}
      hint="Coordinators see it. A neighbor sees it once you accept their request."
      disabled={saving}
      bind:value={draft.contact}
      bind:call={draft.contact_call}
      bind:text={draft.contact_text}
    />

    {#if !member}
      <label class="lt-check">
        <input type="checkbox" bind:checked={listed} disabled={saving} />
        <span>List me publicly as a member</span>
      </label>
      <p class="lt-muted note">{listingNote(publicMemberList)} Its admins and members see you either way.</p>
    {/if}

    {#if tried && problem}
      <p class="lt-error-text note">{problem}</p>
    {/if}

    <div class="lt-actions">
      {#if mine}
        <button type="submit" class="lt-btn lt-btn-primary lt-btn-sm" disabled={saving || !changed}>
          {saving ? 'Saving...' : 'Save'}
        </button>
        {#if offerAskAgain}
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" disabled={saving} onclick={askAgain}>
            Ask again
          </button>
        {/if}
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
  {/if}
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
  .area-line { margin: 0; }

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
