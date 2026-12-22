<script>
  // The form a request for help is written on, for both doors
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
  // A member asks for themselves (`mode="ask"`): they read the help type's
  // "Before you ask" and may say how to reach them. A coordinator takes one
  // down (`mode="enter"`) for a person who needs no account, or for the
  // patch itself. Several dates make a request each.
  import { Plus, X } from 'phosphor-svelte';
  import SegmentedControl from './SegmentedControl.svelte';
  import {
    MAX_DATES, MAX_HANDS, MAX_RECIPIENT_CONTACT, MAX_RECIPIENT_NAME, MAX_REQUEST_ADDRESS, MAX_REQUEST_DESCRIPTION,
    emptyRequest, requestProblem,
  } from '../lib/helpRequests.js';

  let { mode = 'enter', kinds = [], areas = [], patchName = '', saving = false, onsubmit = () => {} } = $props();

  let draft = $state(emptyRequest(mode));
  let tried = $state(false);

  // One help type is not a choice.
  $effect(() => {
    if (kinds.length === 1 && !draft.kind_id) draft.kind_id = kinds[0].id;
  });

  let asking = $derived(mode === 'ask');
  let kind = $derived(kinds.find((k) => k.id === draft.kind_id) || null);
  let problem = $derived(requestProblem(draft));

  function submit() {
    tried = true;
    if (saving || problem) return;
    onsubmit(draft);
  }
</script>

<form class="form" onsubmit={(e) => { e.preventDefault(); submit(); }}>
  {#if !asking}
    <SegmentedControl
      label="Who it is for"
      value={draft.for}
      options={[
        { value: 'person', label: 'A person' },
        { value: 'patch', label: patchName || 'This patch' },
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
  {/if}

  {#if kinds.length > 1}
    <label class="lt-label">
      Help type
      <select class="lt-field" bind:value={draft.kind_id}>
        <option value="">Choose</option>
        {#each kinds as k (k.id)}
          <option value={k.id}>{k.name}</option>
        {/each}
      </select>
    </label>
  {:else if kind}
    <h3 class="kind">{kind.name}</h3>
  {/if}

  {#if asking && kind}
    {#if kind.description}<p class="about">{kind.description}</p>{/if}
    {#if kind.guidelines_ask}
      <div class="before">
        <h4 class="before-title">Before you ask</h4>
        <p class="before-text">{kind.guidelines_ask}</p>
      </div>
    {/if}
  {/if}

  {#if areas.length > 0}
    <label class="lt-label">
      Area
      <select class="lt-field" bind:value={draft.area_id}>
        <option value="">Not sure</option>
        {#each areas as area (area.id)}
          <option value={area.id}>{area.name}</option>
        {/each}
      </select>
    </label>
  {/if}

  <label class="lt-label">
    {asking ? 'What you need' : 'What is needed'}
    <textarea class="lt-field" rows="3" maxlength={MAX_REQUEST_DESCRIPTION} bind:value={draft.description}></textarea>
  </label>

  <label class="lt-label">
    Address
    <input type="text" class="lt-field" maxlength={MAX_REQUEST_ADDRESS} bind:value={draft.address} />
    <span class="hint lt-muted">A volunteer sees it after they accept.</span>
  </label>

  {#if asking}
    <label class="lt-label">
      How to reach you
      <input type="text" class="lt-field" maxlength={MAX_RECIPIENT_CONTACT} placeholder="Phone or email" bind:value={draft.contact} />
    </label>
  {/if}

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
    <button type="submit" class="lt-btn lt-btn-primary" disabled={saving}>
      {saving ? 'Sending...' : asking ? 'Ask' : 'Add'}
    </button>
  </div>
</form>

<style>
  .form {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .kind { font-size: 1.05rem; margin: 0; overflow-wrap: anywhere; }
  .about { margin: 0; overflow-wrap: anywhere; }

  .before-title { font-size: 0.92rem; margin: 0 0 0.25rem; }
  .before-text { margin: 0; white-space: pre-line; overflow-wrap: anywhere; }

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
