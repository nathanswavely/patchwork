<script>
  // A patch's locations, kept as one list of equals
  // (docs/adr/2026-12-12-no-location-is-the-main-one.md). Each is a name, an
  // address and an optional marker, and docs/adr/082 holds per location: the
  // address never sets the marker, and a gazetteer's guess becomes a map
  // location only when somebody confirms it.
  //
  // Laid out as the Links list beside it is: a row opens to edit, Reorder
  // swaps the rows for arrows, and a dashed button adds one.
  //
  // `whole` is false for somebody who may edit the patch but not keep its
  // list (an unclaimed patch, which has one location until it is claimed).
  // They edit that one through the patch's own fields.
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import ConfirmAction from './ConfirmAction.svelte';
  import MapLocationPicker from './MapLocationPicker.svelte';
  import { suggestPlace, worthLookingUp } from '../lib/placeSuggestion.js';
  import {
    locationsOf, isPlaced, locationName, locationsBody,
    MAX_LOCATIONS, MAX_LOCATION_LABEL, MAX_LOCATION_ADDRESS,
  } from '../lib/patchLocations.js';
  import { ArrowUp, ArrowDown, PencilSimple, Plus } from 'phosphor-svelte';

  let { slug = '', node = null, whole = true, mapCenter = null, onChanged = () => {} } = $props();

  let list = $derived(locationsOf(node));
  // -1 closed, list.length a new one, otherwise the row being edited.
  let editing = $state(-1);
  let draft = $state({ id: '', label: '', address: '', latitude: null, longitude: null });
  let placing = $state(false);
  let reordering = $state(false);
  let saving = $state(false);
  let suggestion = $state(null);
  let lookingUp = $state(false);

  let canAdd = $derived(whole ? list.length < MAX_LOCATIONS : list.length === 0);
  let draftReady = $derived(!!draft.address.trim() || isPlaced(draft));

  // A location that is only a marker has no words of its own.
  function nameOf(location) {
    return locationName(location) || 'Map location';
  }

  function open(i) {
    const from = list[i];
    draft = from
      ? { id: from.id || '', label: from.label || '', address: from.address || '', latitude: from.latitude ?? null, longitude: from.longitude ?? null }
      : { id: '', label: '', address: '', latitude: null, longitude: null };
    editing = i;
    placing = false;
    suggestion = null;
    reordering = false;
  }

  function close() {
    editing = -1;
    placing = false;
    suggestion = null;
  }

  // The lookup runs when the picker opens, and only for a location nobody
  // has placed: proposing over a marker a person chose is what the confirm
  // step exists to prevent.
  async function openPicker() {
    placing = true;
    suggestion = null;
    if (isPlaced(draft)) return;
    const address = draft.address.trim();
    if (!worthLookingUp(address)) return;
    lookingUp = true;
    try {
      suggestion = await suggestPlace(address);
    } finally {
      lookingUp = false;
    }
  }

  async function persist(next, done) {
    saving = true;
    try {
      if (whole) {
        await api(`nodes/${slug}/locations`, { method: 'PUT', body: locationsBody(next) });
      } else {
        const only = locationsBody(next).locations[0] || { address: '', latitude: null, longitude: null };
        await api(`nodes/${slug}`, {
          method: 'PATCH',
          body: { address: only.address, latitude: only.latitude, longitude: only.longitude },
        });
      }
      showToast(done, 'success');
      close();
      onChanged();
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      saving = false;
    }
  }

  function withDraft(extra = {}) {
    const entry = { ...draft, ...extra };
    const next = list.slice();
    if (editing >= 0 && editing < list.length) next[editing] = entry;
    else next.push(entry);
    return next;
  }

  function save() {
    if (!draftReady || saving) return;
    persist(withDraft(), 'Location saved');
  }

  // The picker has its own Save, and it means what it says: the marker is
  // saved with whatever else is in the form.
  function saveMarker(lat, lng) {
    persist(withDraft({ latitude: lat, longitude: lng }), 'Map location saved');
  }

  function removeMarker() {
    persist(withDraft({ latitude: null, longitude: null }), 'Removed from map');
  }

  function remove(i) {
    persist(list.filter((_, at) => at !== i), 'Location removed');
  }

  function move(i, by) {
    const to = i + by;
    if (to < 0 || to >= list.length) return;
    const next = list.slice();
    [next[i], next[to]] = [next[to], next[i]];
    persist(next, 'Order saved');
  }
</script>

{#snippet form()}
  <div class="loc-form">
    {#if whole}
      <label class="lt-label" for="loc-label">Name</label>
      <input
        id="loc-label"
        type="text"
        class="lt-field loc-input"
        maxlength={MAX_LOCATION_LABEL}
        placeholder="e.g. Studio"
        bind:value={draft.label}
      />
    {/if}
    <label class="lt-label" for="loc-address">Address</label>
    <input
      id="loc-address"
      type="text"
      class="lt-field loc-input"
      maxlength={MAX_LOCATION_ADDRESS}
      placeholder="e.g. your town or neighborhood"
      bind:value={draft.address}
    />

    <span class="lt-label">Map location</span>
    {#if lookingUp}
      <p class="lt-muted loc-note">Looking for this address...</p>
    {/if}
    {#if placing}
      <MapLocationPicker
        lat={draft.latitude}
        lng={draft.longitude}
        center={mapCenter}
        {saving}
        {suggestion}
        onSave={saveMarker}
        onCancel={() => { placing = false; suggestion = null; }}
      />
    {:else}
      <p class="lt-muted loc-note">
        {isPlaced(draft) ? 'On the map.' : 'Not on the map.'}
        The marker can be approximate, and is separate from the address.
      </p>
      <div class="loc-actions">
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={openPicker} disabled={saving}>
          {isPlaced(draft) ? 'Adjust map location' : 'Set map location'}
        </button>
        {#if isPlaced(draft) && editing < list.length && draft.address.trim()}
          <ConfirmAction
            label="Remove from map"
            confirmLabel="Remove"
            variant="danger"
            disabled={saving}
            onConfirm={removeMarker}
          />
        {/if}
      </div>

      <div class="loc-actions loc-form-end">
        <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={save} disabled={saving || !draftReady}>
          {saving ? 'Saving...' : 'Save'}
        </button>
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={close} disabled={saving}>
          Cancel
        </button>
        {#if editing < list.length}
          <span class="loc-form-remove">
            <ConfirmAction
              label="Remove location"
              confirmLabel="Remove"
              variant="danger"
              disabled={saving}
              onConfirm={() => remove(editing)}
            />
          </span>
        {/if}
      </div>
    {/if}
  </div>
{/snippet}

<div class="locs">
  {#if whole && list.length > 1 && editing === -1}
    <div class="loc-head">
      <button
        type="button"
        class="lt-btn lt-btn-sm"
        class:lt-btn-secondary={!reordering}
        class:lt-btn-primary={reordering}
        aria-pressed={reordering}
        onclick={() => { reordering = !reordering; }}
      >{reordering ? 'Done' : 'Reorder'}</button>
    </div>
  {/if}

  {#if list.length > 0}
    <ul class="loc-list">
      {#each list as location, i}
        {@const editable = whole || i === 0}
        <li class="loc-item">
          {#if editing === i}
            {@render form()}
          {:else}
            <svelte:element
              this={editable && !reordering ? 'button' : 'div'}
              type={editable && !reordering ? 'button' : undefined}
              class="loc-row"
              class:loc-row-still={!editable || reordering}
              aria-label={editable && !reordering ? `Edit ${nameOf(location)}` : undefined}
              disabled={editable && !reordering ? saving : undefined}
              onclick={editable && !reordering ? () => open(i) : undefined}
            >
              <span class="loc-text">
                <span class="loc-name">{nameOf(location)}</span>
                <span class="loc-detail lt-muted">
                  {#if location.label && location.address}{location.address}{' · '}{/if}{isPlaced(location) ? 'On the map' : 'Not on the map'}
                </span>
              </span>
              {#if editable && !reordering}
                <PencilSimple size={16} class="loc-pencil" />
              {/if}
            </svelte:element>
            {#if reordering}
              <button
                type="button"
                class="lt-btn lt-btn-secondary loc-move"
                aria-label="Move {nameOf(location)} up"
                disabled={saving || i === 0}
                onclick={() => move(i, -1)}
              ><ArrowUp size={16} /></button>
              <button
                type="button"
                class="lt-btn lt-btn-secondary loc-move"
                aria-label="Move {nameOf(location)} down"
                disabled={saving || i === list.length - 1}
                onclick={() => move(i, 1)}
              ><ArrowDown size={16} /></button>
            {/if}
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if editing === list.length}
    {@render form()}
  {:else if editing === -1 && !reordering && canAdd}
    <button type="button" class="loc-add" onclick={() => open(list.length)} disabled={saving}>
      <Plus size={16} /> Add location
    </button>
  {/if}
</div>

<style>
  .locs {
    padding: 0.2rem 0 0.4rem;
  }

  .loc-head {
    display: flex;
    justify-content: flex-end;
    margin-bottom: 0.4rem;
  }

  .loc-list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .loc-item {
    display: flex;
    align-items: stretch;
    gap: 0.4rem;
  }

  .loc-row {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    min-height: var(--lt-target);
    padding: 0.55rem 0.75rem;
    font: inherit;
    text-align: left;
    color: var(--color-text);
    background: var(--color-surface, transparent);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
  }

  .loc-row:hover:not(.loc-row-still):not(:disabled) {
    border-color: var(--color-text-muted);
  }

  .loc-row-still {
    cursor: default;
  }

  .loc-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
  }

  .loc-name {
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .loc-detail {
    font-size: 0.82rem;
    overflow-wrap: anywhere;
  }

  .loc-row :global(.loc-pencil) {
    flex: none;
    color: var(--color-text-muted);
  }

  .loc-move {
    flex: none;
    padding-left: 0.7rem;
    padding-right: 0.7rem;
  }

  .loc-add {
    display: flex;
    width: 100%;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    margin-top: 0.5rem;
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

  .loc-add:hover:not(:disabled) {
    color: var(--color-text);
    border-color: var(--color-text-muted);
  }

  .loc-form {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.75rem;
    border: 1px solid var(--color-text-muted);
    border-radius: var(--radius);
  }

  .loc-list + .loc-form {
    margin-top: 0.5rem;
  }

  .loc-form .lt-label {
    margin: 0;
  }

  .loc-form .lt-label:not(:first-child) {
    margin-top: 0.35rem;
  }

  .loc-input {
    width: 100%;
  }

  .loc-note {
    font-size: 0.8rem;
    margin: 0;
  }

  .loc-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  .loc-form-end {
    margin-top: 0.6rem;
  }

  .loc-form-remove {
    margin-left: auto;
  }
</style>
