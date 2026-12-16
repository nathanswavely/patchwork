<script>
  // Patch Settings, Help: what a patch's admins set up before it takes any
  // help request (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decisions 2, 3, 5 and 8). The patch's areas, its kinds of help, and for
  // each kind its two guidelines, its questions and its coordinators.
  //
  // One read loads all of it and is not paged. Each part saves on its own:
  // the areas and a kind's coordinators as one PUT of the whole list, a
  // kind's own fields as one PATCH that carries every field.
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { Plus, PencilSimple } from 'phosphor-svelte';
  import HelpAreasEditor from './HelpAreasEditor.svelte';
  import HelpKindEditor from './HelpKindEditor.svelte';
  import {
    helpFromPayload, kindFromPayload, newKindBody, kindNameProblem,
    MAX_KINDS, MAX_KIND_NAME, MAX_KIND_DESCRIPTION,
  } from '../lib/helpSettings.js';

  let { slug = '' } = $props();

  let loading = $state(true);
  // 'none' while the page may be shown, 'closed' when the server says this
  // is not the caller's to read, 'failed' for anything else.
  let trouble = $state('none');
  let help = $state({ can_manage: false, areas: [], kinds: [] });

  // The kind whose form is open, '' for none.
  let openId = $state('');
  let adding = $state(false);
  let fresh = $state({ name: '', description: '' });
  let creating = $state(false);

  let freshProblem = $derived(kindNameProblem(fresh.name, help.kinds));
  let canAddKind = $derived(help.kinds.length < MAX_KINDS);

  $effect(() => {
    if (slug) load();
  });

  async function load() {
    try {
      help = helpFromPayload(await api(`nodes/${slug}/help`));
      trouble = 'none';
    } catch (e) {
      trouble = e.status === 404 || e.status === 403 ? 'closed' : 'failed';
    } finally {
      loading = false;
    }
  }

  function startAdding() {
    fresh = { name: '', description: '' };
    adding = true;
    openId = '';
  }

  async function createKind() {
    if (creating || freshProblem) return;
    creating = true;
    try {
      const made = kindFromPayload(await api(`nodes/${slug}/help/kinds`, { method: 'POST', body: newKindBody(fresh) }));
      help = { ...help, kinds: [...help.kinds, made] };
      adding = false;
      openId = made.id;
      showToast('Kind of help added', 'success');
    } catch (e) {
      showToast(e.message || 'Could not add the kind of help', 'error');
    } finally {
      creating = false;
    }
  }

  function kindChanged(next) {
    help = { ...help, kinds: help.kinds.map((k) => (k.id === next.id ? next : k)) };
  }

  function kindDeleted(id) {
    help = { ...help, kinds: help.kinds.filter((k) => k.id !== id) };
    if (openId === id) openId = '';
  }

  // Coordinators name areas, so a saved list of areas is read back with the
  // kinds beside it.
  function areasSaved() {
    load();
  }

  function summaryOf(kind) {
    const n = kind.coordinators.length;
    if (n === 0) return 'No coordinators yet';
    return n === 1 ? '1 coordinator' : `${n} coordinators`;
  }
</script>

<div class="lt-fade-in">
  <h2>Help</h2>

  {#if loading}
    <p class="lt-muted">Loading...</p>
  {:else if trouble === 'closed'}
    <p class="lt-muted">This patch's own admins keep its help settings.</p>
  {:else if trouble === 'failed'}
    <p class="lt-error-text">Could not load the help settings.</p>
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={load}>Try again</button>
  {:else if !help.can_manage}
    <p class="lt-muted">This patch's own admins keep its help settings.</p>
  {:else}
    <p class="lt-muted subtitle">
      A kind of help is something this patch does for people who ask, such as rides, yard work or meals.
      Each kind has its own guidelines, a few questions for a person who wants to lend a hand, and its own coordinators.
      Nothing set up here is shown outside this page yet.
    </p>

    <section class="help-part">
      <h3>Kinds of help</h3>

      {#if help.kinds.length === 0 && !adding}
        <p class="lt-muted note">This patch has no kinds of help yet.</p>
      {/if}

      {#if help.kinds.length > 0}
        <ul class="kind-list">
          {#each help.kinds as kind (kind.id)}
            <li class="kind-item">
              {#if openId === kind.id}
                <HelpKindEditor
                  {slug}
                  {kind}
                  areas={help.areas}
                  others={help.kinds.filter((k) => k.id !== kind.id)}
                  onChanged={kindChanged}
                  onDeleted={kindDeleted}
                  onClose={() => { openId = ''; }}
                />
              {:else}
                <button
                  type="button"
                  class="kind-row"
                  aria-label="Edit {kind.name}"
                  onclick={() => { openId = kind.id; adding = false; }}
                >
                  <span class="kind-text">
                    <span class="kind-name">
                      {kind.name}{#if !kind.active}{' '}<span class="lt-tag">Off</span>{/if}
                    </span>
                    <span class="kind-detail lt-muted">
                      {#if kind.description}{kind.description}{' · '}{/if}{summaryOf(kind)}
                    </span>
                  </span>
                  <PencilSimple size={16} class="kind-pencil" />
                </button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}

      {#if adding}
        <form class="kind-new" onsubmit={(e) => { e.preventDefault(); createKind(); }}>
          <label class="lt-label">
            Name
            <input
              type="text"
              class="lt-field"
              maxlength={MAX_KIND_NAME}
              placeholder="e.g. Rides"
              bind:value={fresh.name}
            />
          </label>
          <label class="lt-label">
            Description
            <textarea
              class="lt-field"
              rows="2"
              maxlength={MAX_KIND_DESCRIPTION}
              placeholder="One or two sentences on what this is"
              bind:value={fresh.description}
            ></textarea>
          </label>
          {#if fresh.name.trim() && freshProblem}
            <p class="lt-error-text note">{freshProblem}</p>
          {/if}
          <div class="lt-actions">
            <button type="submit" class="lt-btn lt-btn-primary lt-btn-sm" disabled={creating || !!freshProblem}>
              {creating ? 'Adding...' : 'Add'}
            </button>
            <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" disabled={creating} onclick={() => { adding = false; }}>
              Cancel
            </button>
          </div>
        </form>
      {:else if canAddKind}
        <button type="button" class="help-add" onclick={startAdding}>
          <Plus size={16} /> Add a kind of help
        </button>
      {:else}
        <p class="lt-muted note">A patch keeps at most {MAX_KINDS} kinds of help.</p>
      {/if}
    </section>

    <section class="help-part">
      <h3>Areas</h3>
      <HelpAreasEditor {slug} areas={help.areas} onSaved={areasSaved} />
    </section>
  {/if}
</div>

<style>
  h2 { font-size: 1.2rem; margin-bottom: 0.25rem; }
  h3 { font-size: 1rem; margin: 0 0 0.5rem; }
  .subtitle { font-size: 0.85rem; margin-bottom: 1.25rem; max-width: 40rem; }
  .note { font-size: 0.85rem; margin: 0 0 0.5rem; }
  .help-part { margin-bottom: 2rem; }

  .kind-list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .kind-row {
    width: 100%;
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

  .kind-row:hover { border-color: var(--color-text-muted); }

  .kind-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
  }

  .kind-name { font-weight: 600; overflow-wrap: anywhere; }
  .kind-detail { font-size: 0.82rem; overflow-wrap: anywhere; }
  .kind-row :global(.kind-pencil) { flex: none; color: var(--color-text-muted); }

  .kind-new {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    margin-top: 0.5rem;
    padding: 0.75rem;
    border: 1px solid var(--color-text-muted);
    border-radius: var(--radius);
  }

  .help-add {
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

  .help-add:hover:not(:disabled) {
    color: var(--color-text);
    border-color: var(--color-text-muted);
  }
</style>
