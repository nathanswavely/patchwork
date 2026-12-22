<script>
  // A patch's areas: names on a list its admins write, and never a shape on
  // a map (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 2). Saved as they are changed, with no Save of their own:
  // naming, renaming, moving and removing each send the one PUT of the
  // whole list in order. A row not yet named is not sent. Removing a kept
  // area asks first, since it comes out of the coordinators' grants too.
  //
  // "Not sure" is the last choice every list ends with. It is said in a
  // line under the list and is never a row here.
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { ArrowUp, ArrowDown, Plus, X } from 'phosphor-svelte';
  import {
    areasBody, areasProblem, sameAreas, MAX_AREAS, MAX_AREA_NAME, NOT_SURE,
  } from '../lib/helpSettings.js';

  let { slug = '', areas = [], onSaved = () => {} } = $props();

  // `key` tells the rows apart while a new one has no id yet.
  let made = 0;
  function rowsOf(list) {
    return list.map((a) => ({ key: a.id || `new-${++made}`, id: a.id || '', name: a.name || '' }));
  }

  let draft = $state(rowsOf(untrack(() => areas)));
  let saving = $state(false);

  // What the server holds, as of the last save here.
  let stored = $state(untrack(() => areas));
  // The key of the row being asked about before it is removed, '' for none.
  let removing = $state('');

  // A new row with no name yet is on the page and not in the list.
  let named = $derived(draft.filter((a) => a.id || a.name.trim()));
  let problem = $derived(areasProblem(named));
  let canAdd = $derived(draft.length < MAX_AREAS);

  function add() {
    if (!canAdd) return;
    draft = [...draft, { key: `new-${++made}`, id: '', name: '' }];
  }

  function remove(area) {
    removing = '';
    draft = draft.filter((a) => a.key !== area.key);
    if (area.id) save();
  }

  function move(i, by) {
    const to = i + by;
    if (to < 0 || to >= draft.length) return;
    const next = draft.slice();
    [next[i], next[to]] = [next[to], next[i]];
    draft = next;
    save();
  }

  async function save() {
    if (saving || problem || sameAreas(named, stored)) return;
    saving = true;
    try {
      const data = await api(`nodes/${slug}/help/areas`, { method: 'PUT', body: areasBody(named) });
      stored = Array.isArray(data?.areas) ? data.areas : [];
      // Rows still waiting for a name stay where they are, at the end.
      draft = [...rowsOf(stored), ...draft.filter((a) => !a.id && !a.name.trim())];
      showToast('Areas saved', 'success');
      onSaved();
    } catch (e) {
      showToast(e.message || 'Could not save the areas', 'error');
    } finally {
      saving = false;
    }
  }
</script>

<div class="areas">
  <p class="lt-muted area-note">
    A label that marks a patch as serving a specific geographic area, like Southeast or West End. No logic/mapping data accesses it.
  </p>

  {#if draft.length > 0}
    <ul class="area-list">
      {#each draft as area, i (area.key)}
        <li class="area-item">
          <input
            type="text"
            class="lt-field area-input"
            maxlength={MAX_AREA_NAME}
            placeholder="Name of the area"
            aria-label="Area {i + 1}"
            disabled={saving}
            bind:value={area.name}
            onchange={save}
          />
          {#if removing === area.key}
            <button type="button" class="lt-btn lt-btn-danger" disabled={saving} onclick={() => remove(area)}>Remove</button>
            <button type="button" class="lt-btn lt-btn-secondary" onclick={() => { removing = ''; }}>Cancel</button>
          {:else}
            <button
              type="button"
              class="lt-btn lt-btn-secondary area-move"
              aria-label="Move {area.name || 'this area'} up"
              disabled={saving || i === 0}
              onclick={() => move(i, -1)}
            ><ArrowUp size={16} /></button>
            <button
              type="button"
              class="lt-btn lt-btn-secondary area-move"
              aria-label="Move {area.name || 'this area'} down"
              disabled={saving || i === draft.length - 1}
              onclick={() => move(i, 1)}
            ><ArrowDown size={16} /></button>
            <button
              type="button"
              class="lt-btn lt-btn-secondary area-move"
              aria-label="Remove {area.name || 'this area'}"
              disabled={saving}
              onclick={() => { if (area.id) removing = area.key; else remove(area); }}
            ><X size={16} /></button>
          {/if}
        </li>
      {/each}
    </ul>
    {#if problem}
      <p class="lt-error-text area-note area-said">{problem}</p>
    {:else if removing}
      <p class="lt-muted area-note area-said">A removed area is removed from coordinator coverage. A coordinator left with no area covers nothing until you choose again.</p>
    {/if}
    <p class="lt-muted area-note">
      A person may provide "{NOT_SURE}" as their area, and those requests go to the overarching coordinators.
    </p>
  {/if}

  {#if canAdd}
    <button type="button" class="area-add" onclick={add} disabled={saving}>
      <Plus size={16} /> Add an area
    </button>
  {:else}
    <p class="lt-muted area-note">Up to {MAX_AREAS} areas.</p>
  {/if}

</div>

<style>
  .area-note { font-size: 0.82rem; margin: 0 0 0.6rem; max-width: 40rem; }

  .area-list {
    list-style: none;
    padding: 0;
    margin: 0 0 0.5rem;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .area-item {
    display: flex;
    align-items: stretch;
    gap: 0.4rem;
  }

  .area-input { flex: 1; min-width: 0; }

  .area-move {
    flex: none;
    padding-left: 0.7rem;
    padding-right: 0.7rem;
  }

  .area-add {
    display: flex;
    width: 100%;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    min-height: var(--lt-target);
    padding: 0.5rem 0.75rem;
    font: inherit;
    font-weight: 600;
    color: var(--color-text-muted);
    background: none;
    border: 1.5px dashed var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
  }

  .area-add:hover:not(:disabled) {
    color: var(--color-text);
    border-color: var(--color-text-muted);
  }

  .area-said { margin-top: 0; }
</style>
