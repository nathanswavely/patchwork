<script>
  // The coordinators of one kind of help
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 3). A coordinator is a member or admin of the patch holding a
  // grant on this kind, and not a role. Where the patch keeps areas the
  // grant covers every area or names the ones it covers.
  //
  // This edits `rows`, the page's draft of the whole set; the page saves it
  // with the rest of the kind (HelpKindEditor). A person is added and their
  // areas are changed in one small dialog: chosen from the patch's members,
  // searched on the server, then what they cover.
  import Modal from './Modal.svelte';
  import { api } from '../lib/api.js';
  import { Plus, X } from 'phosphor-svelte';
  import { coveringNothing, MAX_COORDINATORS } from '../lib/helpSettings.js';

  let { slug = '', kind, areas = [], rows = $bindable([]), disabled = false } = $props();

  // The dialog: closed, searching for somebody to add, or on one person's
  // areas (`pick`), who is new or already a row.
  let open = $state(false);
  let pick = $state(null);

  let query = $state('');
  let found = $state([]);
  let searching = $state(false);
  let searched = $state(false);
  let asked = 0;
  let timer = null;

  let chosen = $derived(new Set(rows.map((r) => r.user_id)));
  let canAdd = $derived(rows.length < MAX_COORDINATORS);
  // In a patch that keeps no areas there is nothing to choose, so a stored
  // grant that covers nothing is said in a line and mended by saving.
  let stranded = $derived(areas.length === 0 ? coveringNothing(kind, areas) : []);

  function nameOf(person) {
    return person.display_name || person.username;
  }

  // What a row covers, in the patch's order.
  function covers(row) {
    if (areas.length === 0 || row.all_areas) return 'Every area';
    const named = areas.filter((a) => row.area_ids.includes(a.id)).map((a) => a.name);
    return named.length > 0 ? named.join(', ') : 'No areas';
  }

  function startAdding() {
    query = '';
    found = [];
    searched = false;
    pick = null;
    open = true;
  }

  function startChanging(row) {
    pick = { ...row, area_ids: row.area_ids.slice(), isNew: false };
    open = true;
  }

  function close() {
    open = false;
    pick = null;
  }

  function typed() {
    if (timer) clearTimeout(timer);
    const q = query.trim();
    if (!q) {
      found = [];
      searched = false;
      return;
    }
    timer = setTimeout(() => look(q), 200);
  }

  // The members list is paged, so the server does the finding: a search
  // sent as `search` reaches every member, where a page filtered here
  // would reach the first twenty.
  async function look(q) {
    const mine = ++asked;
    searching = true;
    try {
      const data = await api(`nodes/${slug}/members?search=${encodeURIComponent(q)}&limit=8`);
      if (mine !== asked) return;
      // A coordinator is an admin or a member, never a follower.
      found = (data?.items || []).filter((m) => m.user_id && (m.role === 'admin' || m.role === 'member'));
      searched = true;
    } catch {
      if (mine === asked) found = [];
    } finally {
      if (mine === asked) searching = false;
    }
  }

  function choose(person) {
    if (!canAdd || chosen.has(person.user_id)) return;
    pick = {
      user_id: person.user_id,
      username: person.username || '',
      display_name: person.display_name || '',
      all_areas: true,
      area_ids: [],
      isNew: true,
    };
    // With no areas there is nothing more to ask.
    if (areas.length === 0) done();
  }

  function toggleArea(areaId, on) {
    const without = pick.area_ids.filter((id) => id !== areaId);
    pick.area_ids = on ? [...without, areaId] : without;
  }

  let pickProblem = $derived(!!pick && !pick.all_areas && pick.area_ids.length === 0);

  function done() {
    if (!pick || pickProblem) return;
    const { isNew, ...row } = pick;
    rows = isNew ? [...rows, row] : rows.map((r) => (r.user_id === row.user_id ? row : r));
    close();
  }

  function remove(userId) {
    rows = rows.filter((r) => r.user_id !== userId);
  }
</script>

<div class="coords">
  <p class="lt-hint">
    The people who administrate this help-type.
  </p>

  {#if rows.length > 0}
    <ul class="coord-list">
      {#each rows as row (row.user_id)}
        <li class="coord-item">
          <div class="coord-text">
            <span class="coord-name">
              {nameOf(row)}{#if row.username && row.display_name && row.display_name !== row.username}{' '}<span class="lt-muted coord-handle">@{row.username}</span>{/if}
            </span>
            <span class="lt-muted coord-covers">{covers(row)}</span>
          </div>
          {#if areas.length > 0}
            <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" {disabled} onclick={() => startChanging(row)}>
              Change
            </button>
          {/if}
          <button
            type="button"
            class="lt-btn lt-btn-secondary coord-remove"
            aria-label="Remove {nameOf(row)}"
            {disabled}
            onclick={() => remove(row.user_id)}
          ><X size={16} /></button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="lt-muted coord-note">No coordinators yet.</p>
  {/if}

  {#if canAdd}
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm coord-add" {disabled} onclick={startAdding}>
      <Plus size={14} /> Add a coordinator
    </button>
  {:else}
    <p class="lt-muted coord-note">Up to {MAX_COORDINATORS} coordinators.</p>
  {/if}

  {#if stranded.length > 0}
    <p class="lt-muted coord-note">
      No areas left for {stranded.map(nameOf).join(', ')}. Saving sets every area.
    </p>
  {/if}
</div>

<Modal {open} label={pick ? nameOf(pick) : 'Add a coordinator'} onClose={close}>
  {#if pick}
    <h3 class="dialog-title">{nameOf(pick)}</h3>
    <div class="coord-cover" role="group" aria-label="What {nameOf(pick)} covers">
      <label class="lt-check">
        <input type="radio" name="cover-{kind.id}" checked={pick.all_areas} onchange={() => { pick.all_areas = true; }} />
        Every area
      </label>
      <label class="lt-check">
        <input type="radio" name="cover-{kind.id}" checked={!pick.all_areas} onchange={() => { pick.all_areas = false; }} />
        Named areas
      </label>
    </div>
    {#if !pick.all_areas}
      <div class="coord-areas">
        {#each areas as area (area.id)}
          <label class="lt-check">
            <input
              type="checkbox"
              checked={pick.area_ids.includes(area.id)}
              onchange={(e) => toggleArea(area.id, e.currentTarget.checked)}
            />
            {area.name}
          </label>
        {/each}
      </div>
    {/if}
    <div class="lt-actions dialog-actions">
      <button type="button" class="lt-btn lt-btn-primary" disabled={pickProblem} onclick={done}>
        {pick.isNew ? 'Add' : 'Done'}
      </button>
      <button type="button" class="lt-btn lt-btn-secondary" onclick={close}>Cancel</button>
    </div>
  {:else}
    <label class="lt-label">
      Add a coordinator
      <input
        type="search"
        class="lt-field"
        placeholder="Search members"
        autocomplete="off"
        bind:value={query}
        oninput={typed}
      />
    </label>
    {#if query.trim()}
      {#if found.length > 0}
        <ul class="found-list">
          {#each found as person (person.user_id)}
            <li>
              <button
                type="button"
                class="found-row"
                disabled={chosen.has(person.user_id)}
                onclick={() => choose(person)}
              >
                <span>{nameOf(person)}</span>
                <span class="lt-muted found-detail">
                  {#if chosen.has(person.user_id)}already a coordinator{:else}@{person.username}{/if}
                </span>
              </button>
            </li>
          {/each}
        </ul>
      {:else if searched && !searching}
        <p class="lt-muted coord-note">No members found.</p>
      {/if}
    {/if}
  {/if}
</Modal>

<style>
  .coords { display: flex; flex-direction: column; gap: 0.6rem; }
  .coord-note { font-size: 0.82rem; margin: 0; }

  .coord-list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .coord-item {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
  }

  .coord-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
  }

  .coord-covers { font-size: 0.82rem; overflow-wrap: anywhere; }
  .coord-add { align-self: flex-start; }
  .dialog-title { font-size: 1.05rem; margin: 0 0 0.75rem; overflow-wrap: anywhere; }
  .dialog-actions { margin-top: 1rem; }
  .found-list { margin-top: 0.5rem; }

  .coord-name { font-weight: 600; overflow-wrap: anywhere; }
  .coord-handle { font-weight: 400; font-size: 0.85rem; }
  .coord-remove { flex: none; padding-left: 0.7rem; padding-right: 0.7rem; }

  .coord-cover,
  .coord-areas {
    display: flex;
    flex-wrap: wrap;
    gap: 0 1.25rem;
    font-size: 0.9rem;
  }

  .coord-areas {
    padding-left: 0.75rem;
    border-left: 2px solid var(--color-border);
  }

  .found-list {
    list-style: none;
    padding: 0;
    margin: 0;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
  }

  .found-list li + li { border-top: 1px solid var(--color-border); }

  .found-row {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    min-height: var(--lt-target);
    padding: 0.4rem 0.75rem;
    font: inherit;
    text-align: left;
    color: var(--color-text);
    background: none;
    border: 0;
    cursor: pointer;
  }

  .found-row:hover:not(:disabled) { background: var(--color-surface); }
  .found-row:disabled { cursor: default; color: var(--color-text-muted); }
  .found-detail { font-size: 0.82rem; }
</style>
