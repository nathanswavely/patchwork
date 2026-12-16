<script>
  // The coordinators of one kind of help
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 3). A coordinator is a member or admin of the patch holding a
  // grant on this kind, and not a role. Where the patch keeps areas the
  // grant covers every area or names the ones it covers.
  //
  // Chosen from the patch's members, searched on the server, and saved as
  // one PUT of the whole set.
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { X } from 'phosphor-svelte';
  import {
    coordinatorRows, coordinatorsBody, coordinatorsProblem, sameCoordinators, coveringNothing,
    MAX_COORDINATORS,
  } from '../lib/helpSettings.js';

  let { slug = '', kind, areas = [], onSaved = () => {} } = $props();

  let rows = $state(coordinatorRows(untrack(() => kind)));
  let saving = $state(false);

  let query = $state('');
  let found = $state([]);
  let searching = $state(false);
  let searched = $state(false);
  let asked = 0;
  let timer = null;

  let chosen = $derived(new Set(rows.map((r) => r.user_id)));
  let problem = $derived(coordinatorsProblem(rows, areas));
  let changed = $derived(!sameCoordinators(rows, kind, areas));
  let canAdd = $derived(rows.length < MAX_COORDINATORS);
  // In a patch that keeps no areas there is nothing to choose, so a stored
  // grant that covers nothing is said in a line and mended by saving.
  let stranded = $derived(areas.length === 0 ? coveringNothing(kind, areas) : []);

  function nameOf(person) {
    return person.display_name || person.username;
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

  function add(person) {
    if (!canAdd || chosen.has(person.user_id)) return;
    rows = [...rows, {
      user_id: person.user_id,
      username: person.username || '',
      display_name: person.display_name || '',
      all_areas: true,
      area_ids: [],
    }];
    query = '';
    found = [];
    searched = false;
  }

  function remove(userId) {
    rows = rows.filter((r) => r.user_id !== userId);
  }

  function setEverywhere(row, everywhere) {
    row.all_areas = everywhere;
  }

  function toggleArea(row, areaId, on) {
    const without = row.area_ids.filter((id) => id !== areaId);
    row.area_ids = on ? [...without, areaId] : without;
  }

  function undo() {
    rows = coordinatorRows(kind);
  }

  async function save() {
    if (saving || problem || !changed) return;
    saving = true;
    try {
      const data = await api(`nodes/${slug}/help/kinds/${kind.id}/coordinators`, {
        method: 'PUT',
        body: coordinatorsBody(rows, areas),
      });
      const saved = Array.isArray(data?.coordinators) ? data.coordinators : [];
      rows = coordinatorRows({ coordinators: saved });
      onSaved(saved);
      showToast('Coordinators saved', 'success');
    } catch (e) {
      showToast(e.message || 'Could not save the coordinators', 'error');
    } finally {
      saving = false;
    }
  }
</script>

<div class="coords">
  <p class="lt-hint">
    A coordinator handles this kind of help. It is held kind by kind and gives no say over this patch's settings.
  </p>

  {#if rows.length > 0}
    <ul class="coord-list">
      {#each rows as row (row.user_id)}
        <li class="coord-item">
          <div class="coord-head">
            <span class="coord-name">
              {nameOf(row)}{#if row.username && row.display_name && row.display_name !== row.username}{' '}<span class="lt-muted coord-handle">@{row.username}</span>{/if}
            </span>
            <button
              type="button"
              class="lt-btn lt-btn-secondary coord-remove"
              aria-label="Remove {nameOf(row)}"
              disabled={saving}
              onclick={() => remove(row.user_id)}
            ><X size={16} /></button>
          </div>
          {#if areas.length > 0}
            <div class="coord-cover" role="group" aria-label="What {nameOf(row)} covers">
              <label class="lt-check">
                <input
                  type="radio"
                  name="cover-{kind.id}-{row.user_id}"
                  checked={row.all_areas}
                  disabled={saving}
                  onchange={() => setEverywhere(row, true)}
                />
                Every area
              </label>
              <label class="lt-check">
                <input
                  type="radio"
                  name="cover-{kind.id}-{row.user_id}"
                  checked={!row.all_areas}
                  disabled={saving}
                  onchange={() => setEverywhere(row, false)}
                />
                Named areas
              </label>
            </div>
            {#if !row.all_areas}
              <div class="coord-areas">
                {#each areas as area (area.id)}
                  <label class="lt-check">
                    <input
                      type="checkbox"
                      checked={row.area_ids.includes(area.id)}
                      disabled={saving}
                      onchange={(e) => toggleArea(row, area.id, e.currentTarget.checked)}
                    />
                    {area.name}
                  </label>
                {/each}
              </div>
            {/if}
          {/if}
        </li>
      {/each}
    </ul>
  {:else}
    <p class="lt-muted coord-note">This kind of help has no coordinators yet.</p>
  {/if}

  {#if canAdd}
    <label class="lt-label">
      Add a coordinator
      <input
        type="search"
        class="lt-field"
        placeholder="Search this patch's members by name"
        autocomplete="off"
        disabled={saving}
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
                onclick={() => add(person)}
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
        <p class="lt-muted coord-note">No member or admin of this patch by that name.</p>
      {/if}
    {/if}
  {:else}
    <p class="lt-muted coord-note">A kind of help has at most {MAX_COORDINATORS} coordinators.</p>
  {/if}

  {#if problem}
    <p class="lt-error-text coord-note">{problem}</p>
  {:else if stranded.length > 0}
    <p class="lt-muted coord-note">
      {stranded.map(nameOf).join(', ')} covered areas this patch no longer keeps, and covers nothing now. Saving has each coordinator here cover everything.
    </p>
  {/if}
  {#if changed}
    <div class="lt-actions">
      <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={save} disabled={saving || !!problem}>
        {saving ? 'Saving...' : 'Save coordinators'}
      </button>
      <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={undo} disabled={saving}>
        Undo changes
      </button>
    </div>
  {/if}
</div>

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
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
  }

  .coord-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }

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
