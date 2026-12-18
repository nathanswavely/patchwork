<script>
  // A request a coordinator takes down: for somebody who phoned, who needs
  // no account, or for the patch itself, such as hands to staff an event
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
  // It is born open, since the person entering it is the one who would
  // have reviewed it. Several dates make a request each.
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { CaretLeft, Plus, X } from 'phosphor-svelte';
  import SegmentedControl from '../components/SegmentedControl.svelte';
  import { helpFromPayload } from '../lib/helpSettings.js';
  import {
    MAX_DATES, MAX_HANDS, MAX_RECIPIENT_CONTACT, MAX_RECIPIENT_NAME, MAX_REQUEST_ADDRESS, MAX_REQUEST_DESCRIPTION,
    createdRequests, emptyRequest, kindsToEnter, requestBody, requestProblem,
  } from '../lib/helpRequests.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);
  let list = $derived(`/patches/${slug}/lend-a-hand/requests`);

  let help = $state(null);
  let failed = $state(false);
  let draft = $state(emptyRequest());
  let saving = $state(false);
  let tried = $state(false);
  let loadedFor = '';

  $effect(() => {
    if (!slug || slug === loadedFor) return;
    loadedFor = slug;
    load(slug);
  });

  async function load(asked) {
    failed = false;
    try {
      const data = helpFromPayload(await api(`nodes/${asked}/help`));
      if (asked !== slug) return;
      help = data;
      const kinds = kindsToEnter(data.kinds);
      if (kinds.length === 1) draft.kind_id = kinds[0].id;
    } catch {
      if (asked === slug) failed = true;
    }
  }

  let kinds = $derived(kindsToEnter(help?.kinds));
  let problem = $derived(requestProblem(draft));

  async function save() {
    tried = true;
    if (saving || problem) return;
    saving = true;
    try {
      const made = createdRequests(await api(`nodes/${slug}/help/requests`, { method: 'POST', body: requestBody(draft) }));
      showToast('Added', 'success');
      navigate(made.length === 1 ? `/patches/${slug}/help/${made[0].id}` : list);
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
    } finally {
      saving = false;
    }
  }
</script>

<div class="lt-fade-in page">
  <a href={list} class="lt-btn lt-btn-ghost lt-btn-sm back" onclick={(e) => { e.preventDefault(); navigate(list); }}>
    <CaretLeft size={14} weight="bold" /> Requests
  </a>

  {#if failed}
    <p class="lt-error-text">Could not load this.</p>
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(slug)}>Try again</button>
  {:else if !help}
    <p class="lt-muted">Loading...</p>
  {:else if kinds.length === 0}
    <p class="lt-muted">No help types are on.</p>
  {:else}
    <form class="form" onsubmit={(e) => { e.preventDefault(); save(); }}>
      <h2 class="title">Add a request</h2>

      <SegmentedControl
        label="Who it is for"
        value={draft.for}
        options={[
          { value: 'person', label: 'A person' },
          { value: 'patch', label: node?.name || 'This patch' },
        ]}
        onchange={(v) => { draft.for = v; }}
      />

      {#if draft.for === 'person'}
        <label class="lt-label">
          Name
          <input type="text" class="lt-field" maxlength={MAX_RECIPIENT_NAME} bind:value={draft.name} />
        </label>
        <label class="lt-label">
          Contact
          <input type="text" class="lt-field" maxlength={MAX_RECIPIENT_CONTACT} placeholder="Phone or email" bind:value={draft.contact} />
        </label>
      {/if}

      <label class="lt-label">
        Help type
        <select class="lt-field" bind:value={draft.kind_id}>
          {#if kinds.length > 1}<option value="">Choose</option>{/if}
          {#each kinds as kind (kind.id)}
            <option value={kind.id}>{kind.name}</option>
          {/each}
        </select>
      </label>

      {#if help.areas.length > 0}
        <label class="lt-label">
          Area
          <select class="lt-field" bind:value={draft.area_id}>
            <option value="">Not sure</option>
            {#each help.areas as area (area.id)}
              <option value={area.id}>{area.name}</option>
            {/each}
          </select>
        </label>
      {/if}

      <label class="lt-label">
        What is needed
        <textarea class="lt-field" rows="3" maxlength={MAX_REQUEST_DESCRIPTION} bind:value={draft.description}></textarea>
      </label>

      <label class="lt-label">
        Address
        <input type="text" class="lt-field" maxlength={MAX_REQUEST_ADDRESS} bind:value={draft.address} />
        <span class="hint lt-muted">A volunteer sees it after they accept.</span>
      </label>

      <fieldset class="dates">
        <legend class="lt-label">When</legend>
        {#each draft.dates as _, i (i)}
          <div class="date">
            <input type="date" class="lt-field" aria-label="Date" bind:value={draft.dates[i]} />
            {#if draft.dates.length > 1}
              <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" aria-label="Remove date" onclick={() => { draft.dates = draft.dates.filter((__, j) => j !== i); }}>
                <X size={14} weight="bold" />
              </button>
            {/if}
          </div>
        {/each}
        {#if draft.dates.length < MAX_DATES}
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm add" onclick={() => { draft.dates = [...draft.dates, '']; }}>
            <Plus size={14} weight="bold" /> Add a date
          </button>
        {/if}
      </fieldset>

      <label class="lt-label hands">
        People needed
        <input type="number" class="lt-field" min="1" max={MAX_HANDS} bind:value={draft.hands_wanted} />
      </label>

      {#if tried && problem}
        <p class="lt-error-text note">{problem}</p>
      {/if}

      <div class="lt-actions">
        <button type="submit" class="lt-btn lt-btn-primary" disabled={saving}>{saving ? 'Saving...' : 'Add'}</button>
      </div>
    </form>
  {/if}
</div>

<style>
  .page { max-width: 36rem; }
  .back { margin-bottom: 0.5rem; }

  .form {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .title { font-size: 1.2rem; margin: 0; }
  .hint { font-size: 0.82rem; font-weight: 400; }
  .note { margin: 0; }

  .dates {
    border: 0;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .date { display: flex; gap: 0.4rem; align-items: center; }
  .date .lt-field { flex: 1; }
  .add { align-self: flex-start; }
  .hands { max-width: 10rem; }
</style>
