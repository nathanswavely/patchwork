<script>
  // A patch's areas: names on a list its admins write, and never a shape on
  // a map (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 2). Edited here as a draft and saved as one PUT of the whole
  // list in order, so a rename, a move and a removal land together.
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

  let problem = $derived(areasProblem(draft));
  let changed = $derived(!sameAreas(draft, areas));
  let canAdd = $derived(draft.length < MAX_AREAS);

  function add() {
    if (!canAdd) return;
    draft = [...draft, { key: `new-${++made}`, id: '', name: '' }];
  }

  function remove(i) {
    draft = draft.filter((_, at) => at !== i);
  }

  function move(i, by) {
    const to = i + by;
    if (to < 0 || to >= draft.length) return;
    const next = draft.slice();
    [next[i], next[to]] = [next[to], next[i]];
    draft = next;
  }

  function undo() {
    draft = rowsOf(areas);
  }

  async function save() {
    if (saving || problem || !changed) return;
    saving = true;
    try {
      const data = await api(`nodes/${slug}/help/areas`, { method: 'PUT', body: areasBody(draft) });
      draft = rowsOf(Array.isArray(data?.areas) ? data.areas : []);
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
    An area is a named part of the ground this patch serves, such as Southeast or West End.
    It is a name on this list and nothing is worked out from an address. A patch that keeps no list has no areas.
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
          />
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
            onclick={() => remove(i)}
          ><X size={16} /></button>
        </li>
      {/each}
    </ul>
    <p class="lt-muted area-note">
      A person who cannot name their area is offered "{NOT_SURE}", and those requests go to the coordinators who cover every area.
    </p>
  {/if}

  {#if canAdd}
    <button type="button" class="area-add" onclick={add} disabled={saving}>
      <Plus size={16} /> Add an area
    </button>
  {:else}
    <p class="lt-muted area-note">A patch keeps at most {MAX_AREAS} areas.</p>
  {/if}

  {#if changed}
    {#if problem}
      <p class="lt-error-text area-note">{problem}</p>
    {:else if draft.length < areas.length}
      <p class="lt-muted area-note">A removed area is taken out of what each coordinator covers. A coordinator left with no area covers nothing until you choose again.</p>
    {/if}
    <div class="lt-actions area-actions">
      <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={save} disabled={saving || !!problem}>
        {saving ? 'Saving...' : 'Save areas'}
      </button>
      <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={undo} disabled={saving}>
        Undo changes
      </button>
    </div>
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

  .area-actions { margin-top: 0.75rem; }
</style>
