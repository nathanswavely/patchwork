<script>
  // One kind of help, open for editing: its name and description, whether
  // it is on, its two guidelines, its questions and its coordinators
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decisions 5 and 8).
  //
  // A page of its own with one Save. The API keeps a kind and its
  // coordinators behind two doors, so Save sends the PATCH that carries
  // every field the kind has (its two switches as they stand, so nothing
  // is left to a default) and then the PUT of the whole set of
  // coordinators, each only if it changed. Each switch is its own PATCH of
  // that field alone and leaves an unsaved form as it was. "People can ask
  // to volunteer" is the one place the consequence of a coordinator's yes
  // is said to the admins who open it.
  //
  // Leaving with something unsaved asks first: the router's leave guard for
  // a move inside the app, beforeunload for the tab.
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { navigate, setLeaveGuard } from '../stores/router.svelte.js';
  import Modal from './Modal.svelte';
  import { Plus, X } from 'phosphor-svelte';
  import ConfirmAction from './ConfirmAction.svelte';
  import ToggleSwitch from './ToggleSwitch.svelte';
  import HelpCoordinatorsEditor from './HelpCoordinatorsEditor.svelte';
  import {
    kindFromPayload, kindDraft, kindBody, kindProblem, sameKind,
    coordinatorRows, coordinatorsBody, coordinatorsProblem, sameCoordinators,
    MAX_KIND_NAME, MAX_KIND_DESCRIPTION, MAX_GUIDELINES, MAX_QUESTIONS, MAX_QUESTION_PROMPT,
  } from '../lib/helpSettings.js';

  let {
    slug = '',
    kind,
    areas = [],
    others = [],
    onChanged = () => {},
    onDeleted = () => {},
  } = $props();

  let draft = $state(kindDraft(untrack(() => kind)));
  let saving = $state(false);
  let switching = $state(false);

  let rows = $state(coordinatorRows(untrack(() => kind)));

  let kindChanged = $derived(!sameKind(draft, kind));
  let coordsChanged = $derived(!sameCoordinators(rows, kind, areas));
  let changed = $derived(kindChanged || coordsChanged);
  // Only what would be sent is checked, so a stored grant whose areas were
  // all removed does not stand in the way of saving something else.
  let problem = $derived(
    (kindChanged ? kindProblem(draft, others) : '') ||
    (coordsChanged ? coordinatorsProblem(rows, areas) : '')
  );

  // Where the person was going when the page asked first, '' for nowhere.
  let leaving = $state('');
  // Set once the page lets go: after Discard, and after a delete.
  let free = false;

  $effect(() => setLeaveGuard((path) => {
    if (free || !changed) return true;
    leaving = path;
    return false;
  }));

  $effect(() => {
    if (!changed) return;
    const ask = (e) => { e.preventDefault(); };
    window.addEventListener('beforeunload', ask);
    return () => window.removeEventListener('beforeunload', ask);
  });

  function discard() {
    const to = leaving;
    leaving = '';
    free = true;
    navigate(to);
  }
  let canAddQuestion = $derived(draft.questions.length < MAX_QUESTIONS);

  function addQuestion() {
    if (!canAddQuestion) return;
    draft.questions = [...draft.questions, { id: '', prompt: '', required: false }];
  }

  function removeQuestion(i) {
    draft.questions = draft.questions.filter((_, at) => at !== i);
  }

  async function save() {
    // Not while a switch is saving: this sends both switches as they stood.
    if (saving || switching || switchingAsks || switchingRequests || problem || !changed) return;
    saving = true;
    // What is stored now, as far as this save has got.
    let stored = kind;
    try {
      if (kindChanged) {
        const saved = kindFromPayload(await api(`nodes/${slug}/help/kinds/${kind.id}`, {
          method: 'PATCH',
          body: kindBody(draft, kind.active, kind.volunteers_ask),
        }));
        stored = { ...saved, coordinators: kind.coordinators };
        draft = kindDraft(stored);
      }
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
      saving = false;
      return;
    }
    try {
      if (coordsChanged) {
        const data = await api(`nodes/${slug}/help/kinds/${kind.id}/coordinators`, {
          method: 'PUT',
          body: coordinatorsBody(rows, areas),
        });
        stored = { ...stored, coordinators: Array.isArray(data?.coordinators) ? data.coordinators : [] };
        rows = coordinatorRows(stored);
      }
      onChanged(stored);
      showToast('Saved', 'success');
    } catch (e) {
      // The kind's own fields may have saved; the page says what is left.
      onChanged(stored);
      showToast(e.message || 'Could not save the coordinators', 'error');
    } finally {
      saving = false;
    }
  }

  async function setActive(box) {
    const active = box.checked;
    if (switching || saving) {
      box.checked = kind.active;
      return;
    }
    switching = true;
    try {
      const saved = kindFromPayload(await api(`nodes/${slug}/help/kinds/${kind.id}`, {
        method: 'PATCH',
        body: { active },
      }));
      // Only the switch moved. The form keeps what is typed in it.
      onChanged({ ...kind, active: saved.active });
      showToast(saved.active ? `${kind.name} is on` : `${kind.name} is off`, 'success');
    } catch (e) {
      // The switch goes back to what is stored.
      box.checked = kind.active;
      showToast(e.message || 'Could not save', 'error');
    } finally {
      switching = false;
    }
  }

  let switchingRequests = $state(false);

  async function setAsksFrom(box) {
    const asks_from = box.checked ? 'members' : 'nobody';
    if (switchingRequests || saving) {
      box.checked = kind.asks_from === 'members';
      return;
    }
    switchingRequests = true;
    try {
      const saved = kindFromPayload(await api(`nodes/${slug}/help/kinds/${kind.id}`, {
        method: 'PATCH',
        body: { asks_from },
      }));
      onChanged({ ...kind, asks_from: saved.asks_from });
      showToast('Saved', 'success');
    } catch (e) {
      box.checked = kind.asks_from === 'members';
      showToast(e.message || 'Could not save', 'error');
    } finally {
      switchingRequests = false;
    }
  }

  let switchingAsks = $state(false);

  async function setVolunteersAsk(box) {
    const volunteers_ask = box.checked;
    if (switchingAsks || saving) {
      box.checked = kind.volunteers_ask;
      return;
    }
    switchingAsks = true;
    try {
      const saved = kindFromPayload(await api(`nodes/${slug}/help/kinds/${kind.id}`, {
        method: 'PATCH',
        body: { volunteers_ask },
      }));
      onChanged({ ...kind, volunteers_ask: saved.volunteers_ask });
      showToast('Saved', 'success');
    } catch (e) {
      box.checked = kind.volunteers_ask;
      showToast(e.message || 'Could not save', 'error');
    } finally {
      switchingAsks = false;
    }
  }

  async function remove() {
    try {
      await api(`nodes/${slug}/help/kinds/${kind.id}`, { method: 'DELETE' });
      showToast('Deleted', 'success');
      free = true;
      onDeleted(kind.id);
    } catch (e) {
      showToast(e.message || 'Could not delete', 'error');
    }
  }
</script>

<div class="kind-form">
  <h2 class="kind-title">{kind.name}</h2>

  <div class="lt-setting">
    <div class="setting-info">
      <span class="setting-label">On</span>
      <span class="setting-desc lt-muted">Turning it off deletes nothing.</span>
    </div>
    <ToggleSwitch
      checked={kind.active}
      disabled={switching || saving}
      label={kind.name}
      onchange={(e) => setActive(e.currentTarget)}
    />
  </div>

  <div class="lt-setting">
    <div class="setting-info">
      <span class="setting-label">People can ask to volunteer</span>
      <span class="setting-desc lt-muted">Adds "Lend a Hand" to this patch's page. A coordinator's yes makes them a member.</span>
    </div>
    <ToggleSwitch
      checked={kind.volunteers_ask}
      disabled={switchingAsks || saving}
      label="People can ask to volunteer"
      onchange={(e) => setVolunteersAsk(e.currentTarget)}
    />
  </div>

  <div class="lt-setting">
    <div class="setting-info">
      <span class="setting-label">Members can ask for this</span>
      <span class="setting-desc lt-muted">A coordinator reviews each request.</span>
    </div>
    <ToggleSwitch
      checked={kind.asks_from === 'members'}
      disabled={switchingRequests || saving}
      label="Members can ask for this"
      onchange={(e) => setAsksFrom(e.currentTarget)}
    />
  </div>

  <label class="lt-label">
    Name
    <input type="text" class="lt-field" maxlength={MAX_KIND_NAME} bind:value={draft.name} />
  </label>

  <label class="lt-label">
    Description
    <textarea class="lt-field" rows="2" maxlength={MAX_KIND_DESCRIPTION} bind:value={draft.description}></textarea>
  </label>

  <h5 class="part-title">Guidelines</h5>
  <p class="lt-hint">
    Who it is for and what you'll do
  </p>

  <label class="lt-label">
    Before you ask
    <textarea
      class="lt-field"
      rows="6"
      maxlength={MAX_GUIDELINES}
      bind:value={draft.guidelines_ask}
    ></textarea>
    <span class="lt-hint">{draft.guidelines_ask.length} / {MAX_GUIDELINES}</span>
  </label>

  <label class="lt-label">
    Before you lend a hand
    <textarea
      class="lt-field"
      rows="6"
      maxlength={MAX_GUIDELINES}
      bind:value={draft.guidelines_volunteer}
    ></textarea>
    <span class="lt-hint">{draft.guidelines_volunteer.length} / {MAX_GUIDELINES}</span>
  </label>

  <h5 class="part-title">Questions</h5>
  <p class="lt-hint">
    Asked when someone volunteers. Up to {MAX_QUESTIONS}.
  </p>

  {#if draft.questions.length > 0}
    <ul class="question-list">
      {#each draft.questions as question, i}
        <li class="question-item">
          <input
            type="text"
            class="lt-field question-input"
            maxlength={MAX_QUESTION_PROMPT}
            placeholder="e.g. Which days are you free?"
            aria-label="Question {i + 1}"
            bind:value={question.prompt}
          />
          <label class="lt-check question-required">
            <input type="checkbox" bind:checked={question.required} />
            Required
          </label>
          <button
            type="button"
            class="lt-btn lt-btn-secondary question-remove"
            aria-label="Remove question {i + 1}"
            onclick={() => removeQuestion(i)}
          ><X size={16} /></button>
        </li>
      {/each}
    </ul>
  {/if}

  {#if canAddQuestion}
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm question-add" onclick={addQuestion}>
      <Plus size={14} /> Add a question
    </button>
  {/if}

  <h5 class="part-title">Coordinators</h5>
  <HelpCoordinatorsEditor {slug} {kind} {areas} disabled={saving} bind:rows />

  {#if changed && problem}
    <p class="lt-error-text form-note">{problem}</p>
  {/if}
  <div class="lt-actions form-actions">
    <button type="button" class="lt-btn lt-btn-primary" onclick={save} disabled={saving || switching || switchingAsks || switchingRequests || !changed || !!problem}>
      {saving ? 'Saving...' : 'Save'}
    </button>
    {#if changed}
      <span class="lt-muted form-note">Not saved yet</span>
    {/if}
  </div>

  <div class="kind-end">
    <ConfirmAction
      label="Delete"
      confirmLabel="Delete"
      variant="danger"
      onConfirm={remove}
    />
  </div>
</div>

<Modal open={!!leaving} label="Discard changes?" onClose={() => { leaving = ''; }}>
  <h3 class="leave-title">Discard changes?</h3>
  <div class="lt-actions">
    <button type="button" class="lt-btn lt-btn-danger" onclick={discard}>Discard</button>
    <button type="button" class="lt-btn lt-btn-secondary" onclick={() => { leaving = ''; }}>Keep editing</button>
  </div>
</Modal>

<style>
  .kind-form {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .kind-title { font-size: 1.2rem; margin: 0; overflow-wrap: anywhere; }
  .leave-title { font-size: 1.05rem; margin: 0 0 1rem; }
  .part-title { font-size: 0.92rem; margin: 0.9rem 0 0; }

  .setting-info { display: flex; flex-direction: column; gap: 0.1rem; }
  .setting-label { font-size: 0.92rem; font-weight: 500; color: var(--color-text); }
  .setting-desc { font-size: 0.8rem; }

  .question-list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .question-item {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.75rem;
  }

  .question-input { flex: 1 1 14rem; min-width: 0; }
  .question-required { flex: none; font-size: 0.85rem; }
  .question-remove { flex: none; padding-left: 0.7rem; padding-right: 0.7rem; }

  /* On a phone the box takes its own line, so Required and the remove
     button sit together under it and never leave the button alone. */
  @media (max-width: 520px) {
    .question-input { flex-basis: 100%; }
    .question-remove { margin-left: auto; }
  }
  .question-add { align-self: flex-start; }

  .form-note { font-size: 0.82rem; margin: 0; }
  .form-actions { margin-top: 0.75rem; }

  .kind-end {
    display: flex;
    justify-content: flex-end;
    margin-top: 0.9rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border);
  }
</style>
