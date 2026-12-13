<script>
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';

  // The author's edit of an open proposal. It posts a revision, never a
  // PATCH: the server keeps the earlier text and the note beside it, and the
  // History tab lists the note. PATCH refuses title and body for that reason.
  let {
    proposalId = '',
    title: currentTitle = '',
    body: currentBody = '',
    // Ballots are not reset by a revision, and nothing else on the page
    // would tell an author that before they save.
    hasBallots = false,
    // A sense check's answers are cleared by a revision, and the author
    // should know before they save. Only said once there is an answer to clear.
    clearsAnswers = false,
    onSaved = () => {},
    onCancel = () => {},
  } = $props();

  let title = $state(currentTitle);
  let body = $state(currentBody);
  let changeNote = $state('');
  let saving = $state(false);
  let error = $state('');

  async function handleSubmit() {
    error = '';
    const payload = { change_note: changeNote.trim() };
    // Only what moved, so the snapshot's neighbour is not rewritten with
    // itself.
    if (title.trim() !== currentTitle) payload.title = title.trim();
    if (body !== currentBody) payload.body = body;

    if (!title.trim()) {
      error = 'A proposal needs a title.';
      return;
    }
    if (payload.title === undefined && payload.body === undefined) {
      error = 'Nothing has changed.';
      return;
    }
    if (!payload.change_note) {
      error = 'Say what changed.';
      return;
    }

    saving = true;
    try {
      await api(`proposals/${proposalId}/revisions`, { method: 'POST', body: payload });
      showToast('Proposal updated', 'success');
      onSaved();
    } catch (e) {
      error = e.message || 'Failed to save';
    } finally {
      saving = false;
    }
  }
</script>

<form class="revise" onsubmit={(e) => { e.preventDefault(); handleSubmit(); }}>
  <div class="field">
    <label class="lt-label" for="revise-title"><span>Title <span class="lt-required">*</span></span></label>
    <input class="lt-field" id="revise-title" type="text" bind:value={title} disabled={saving} required />
  </div>

  <div class="field">
    <label class="lt-label" for="revise-body">Description</label>
    <textarea class="lt-field" id="revise-body" bind:value={body} rows="8" disabled={saving}></textarea>
  </div>

  <div class="field">
    <label class="lt-label" for="revise-note"><span>What changed <span class="lt-required">*</span></span></label>
    <input class="lt-field" id="revise-note" type="text" bind:value={changeNote} disabled={saving} required />
    <p class="lt-muted hint">
      Shown in this proposal's history.{#if clearsAnswers}{' '}Answers already given are cleared.{/if}{#if hasBallots}{' '}Votes already cast stay as they are.{/if}
    </p>
  </div>

  {#if error}
    <p class="lt-error-text">{error}</p>
  {/if}

  <div class="actions">
    <button type="submit" class="lt-btn lt-btn-primary" disabled={saving}>
      {saving ? 'Saving...' : 'Save changes'}
    </button>
    <button type="button" class="lt-btn lt-btn-secondary" onclick={onCancel} disabled={saving}>Cancel</button>
  </div>
</form>

<style>
  .revise {
    max-width: var(--pw-measure);
    margin-bottom: 1.5rem;
  }

  .field {
    margin-bottom: 1rem;
  }

  /* A field's natural width is its minimum; the form sets the measure. */
  .field .lt-field {
    width: 100%;
  }

  .hint {
    font-size: 0.8rem;
    margin: 0.35rem 0 0;
  }

  .actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
</style>
