<script>
  // One kind of help, open for editing: its name and description, whether
  // it is on, its two guidelines, its questions and its coordinators
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decisions 5 and 8).
  //
  // The form saves with one PATCH that carries every field the kind has,
  // `active` as it stands, so nothing is left to a default. The switch is
  // its own PATCH of `active` alone and leaves an unsaved form as it was.
  // The coordinators save apart, as their own whole set.
  import { untrack } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { Plus, X } from 'phosphor-svelte';
  import ConfirmAction from './ConfirmAction.svelte';
  import ToggleSwitch from './ToggleSwitch.svelte';
  import HelpCoordinatorsEditor from './HelpCoordinatorsEditor.svelte';
  import {
    kindFromPayload, kindDraft, kindBody, kindProblem, sameKind,
    MAX_KIND_NAME, MAX_KIND_DESCRIPTION, MAX_GUIDELINES, MAX_QUESTIONS, MAX_QUESTION_PROMPT,
  } from '../lib/helpSettings.js';

  let {
    slug = '',
    kind,
    areas = [],
    others = [],
    onChanged = () => {},
    onDeleted = () => {},
    onClose = () => {},
  } = $props();

  let draft = $state(kindDraft(untrack(() => kind)));
  let saving = $state(false);
  let switching = $state(false);

  let problem = $derived(kindProblem(draft, others));
  let changed = $derived(!sameKind(draft, kind));
  let canAddQuestion = $derived(draft.questions.length < MAX_QUESTIONS);

  function addQuestion() {
    if (!canAddQuestion) return;
    draft.questions = [...draft.questions, { id: '', prompt: '', required: false }];
  }

  function removeQuestion(i) {
    draft.questions = draft.questions.filter((_, at) => at !== i);
  }

  async function save() {
    if (saving || problem || !changed) return;
    saving = true;
    try {
      const saved = kindFromPayload(await api(`nodes/${slug}/help/kinds/${kind.id}`, {
        method: 'PATCH',
        body: kindBody(draft, kind.active),
      }));
      draft = kindDraft(saved);
      onChanged(saved);
      showToast('Saved', 'success');
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
    } finally {
      saving = false;
    }
  }

  async function setActive(box) {
    const active = box.checked;
    if (switching) return;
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

  async function remove() {
    try {
      await api(`nodes/${slug}/help/kinds/${kind.id}`, { method: 'DELETE' });
      showToast('Kind of help deleted', 'success');
      onDeleted(kind.id);
    } catch (e) {
      showToast(e.message || 'Could not delete', 'error');
    }
  }
</script>

<div class="kind-form">
  <div class="kind-head">
    <h4 class="kind-title">{kind.name}</h4>
    <button type="button" class="lt-btn lt-btn-ghost lt-btn-sm" onclick={onClose}>Close</button>
  </div>

  <div class="lt-setting">
    <div class="setting-info">
      <span class="setting-label">On</span>
      <span class="setting-desc lt-muted">Off keeps this kind and everything written for it, and puts it away until it is turned on again.</span>
    </div>
    <ToggleSwitch
      checked={kind.active}
      disabled={switching}
      label={kind.name}
      onchange={(e) => setActive(e.currentTarget)}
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
    Two texts, one for a person asking and one for a person lending a hand.
    Each says who the help is for, what will and will not be done, and what is not promised.
  </p>

  <label class="lt-label">
    Before you ask
    <textarea
      class="lt-field"
      rows="6"
      maxlength={MAX_GUIDELINES}
      bind:value={draft.guidelines_ask}
    ></textarea>
    <span class="lt-hint">{draft.guidelines_ask.length} of {MAX_GUIDELINES} characters</span>
  </label>

  <label class="lt-label">
    Before you lend a hand
    <textarea
      class="lt-field"
      rows="6"
      maxlength={MAX_GUIDELINES}
      bind:value={draft.guidelines_volunteer}
    ></textarea>
    <span class="lt-hint">{draft.guidelines_volunteer.length} of {MAX_GUIDELINES} characters</span>
  </label>

  <h5 class="part-title">Questions</h5>
  <p class="lt-hint">
    Asked of a person who wants to volunteer for this kind of help. Plain text, up to {MAX_QUESTIONS}.
  </p>

  {#if draft.questions.length > 0}
    <ul class="question-list">
      {#each draft.questions as question, i}
        <li class="question-item">
          <input
            type="text"
            class="lt-field question-input"
            maxlength={MAX_QUESTION_PROMPT}
            placeholder="e.g. Do you have a shovel of your own?"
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

  {#if changed && problem}
    <p class="lt-error-text form-note">{problem}</p>
  {/if}
  <div class="lt-actions form-actions">
    <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={save} disabled={saving || !changed || !!problem}>
      {saving ? 'Saving...' : 'Save'}
    </button>
    {#if changed}
      <span class="lt-muted form-note">Not saved yet</span>
    {/if}
  </div>

  <h5 class="part-title">Coordinators</h5>
  <HelpCoordinatorsEditor
    {slug}
    {kind}
    {areas}
    onSaved={(coordinators) => onChanged({ ...kind, coordinators })}
  />

  <div class="kind-end">
    <ConfirmAction
      label="Delete this kind of help"
      confirmLabel="Delete"
      variant="danger"
      onConfirm={remove}
    />
  </div>
</div>

<style>
  .kind-form {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem;
    border: 1px solid var(--color-text-muted);
    border-radius: var(--radius);
  }

  .kind-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }

  .kind-title { font-size: 1rem; margin: 0; overflow-wrap: anywhere; }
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
  .form-actions { margin-top: 0.25rem; }

  .kind-end {
    display: flex;
    justify-content: flex-end;
    margin-top: 0.9rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border);
  }
</style>
