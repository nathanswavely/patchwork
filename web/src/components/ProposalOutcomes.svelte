<script>
  import { api } from '../lib/api.js';
  import { formatDay } from '../lib/datetime.js';
  import { showToast } from '../stores/toast.svelte.js';
  import MarkdownRenderer from './MarkdownRenderer.svelte';
  import ConfirmAction from './ConfirmAction.svelte';

  // Notes appended to a settled proposal, saying what happens next. Never
  // edited: a correction is a new note, and a withdrawn one stays as a line
  // saying so. Who may add or withdraw is the server's answer
  // (can_add_outcome, can_strike), not a role this component works out.
  let {
    proposalId = '',
    outcomes = [],
    canAdd = false,
    onChanged = () => {},
  } = $props();

  let body = $state('');
  let reviewOn = $state('');
  let saving = $state(false);
  let error = $state('');

  let hasLive = $derived(outcomes.some((o) => !o.struck));
  // The picker's floor is the browser's own date, not UTC's: a person late in
  // the evening west of Greenwich would otherwise be refused their own today.
  // The server accepts anything from a day before UTC today, so this never
  // offers a day it refuses.
  const now = new Date();
  const minDate = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;

  async function handleAdd() {
    error = '';
    if (!body.trim()) {
      error = 'Write what happens next.';
      return;
    }
    saving = true;
    try {
      const payload = { body: body.trim() };
      if (reviewOn) payload.review_on = reviewOn;
      await api(`proposals/${proposalId}/outcomes`, { method: 'POST', body: payload });
      body = '';
      reviewOn = '';
      showToast('Note added', 'success');
      onChanged();
    } catch (e) {
      error = e.message || 'Failed to add the note';
    } finally {
      saving = false;
    }
  }

  async function handleStrike(id) {
    try {
      await api(`proposals/${proposalId}/outcomes/${id}/strike`, { method: 'POST' });
      onChanged();
    } catch (e) {
      showToast(e.message || 'Failed to withdraw the note', 'error');
    }
  }
</script>

<div class="outcomes">
  {#each outcomes as o (o.id)}
    {#if o.struck}
      <div class="struck">
        <p class="lt-muted">
          {#if o.struck_by_author}
            {o.author_name} withdrew a note on {formatDay(o.struck_at)}.
          {:else}
            {o.struck_by_name} withdrew a note by {o.author_name} on {formatDay(o.struck_at)}.
          {/if}
        </p>
        {#if o.body}
          <details>
            <summary>Show the note</summary>
            <MarkdownRenderer content={o.body} />
          </details>
        {/if}
      </div>
    {:else}
      <div class="note">
        <MarkdownRenderer content={o.body} />
        <p class="lt-muted meta">
          {o.author_name}{' · '}{formatDay(o.created_at)}{#if o.review_on}{' · '}Review on {formatDay(o.review_on)}{/if}
        </p>
        {#if o.can_strike}
          <ConfirmAction
            label="Withdraw this note"
            confirmLabel="Withdraw"
            variant="danger"
            onConfirm={() => handleStrike(o.id)}
          />
        {/if}
      </div>
    {/if}
  {/each}

  {#if canAdd}
    <form class="add" onsubmit={(e) => { e.preventDefault(); handleAdd(); }}>
      <div class="field">
        <label class="lt-label" for="outcome-body">{hasLive ? 'Update' : 'Note'}</label>
        <textarea class="lt-field" id="outcome-body" bind:value={body} rows="4" maxlength="2000" disabled={saving}></textarea>
      </div>
      <div class="field">
        <label class="lt-label" for="outcome-review">Review on</label>
        <input class="lt-field date" id="outcome-review" type="date" min={minDate} bind:value={reviewOn} disabled={saving} />
        <p class="lt-muted hint">One reminder is sent on that day.</p>
      </div>
      {#if error}
        <p class="lt-error-text">{error}</p>
      {/if}
      <button type="submit" class="lt-btn lt-btn-primary" disabled={saving}>
        {saving ? 'Adding...' : 'Add note'}
      </button>
    </form>
  {/if}
</div>

<style>
  .outcomes {
    max-width: var(--pw-measure);
  }

  .note {
    margin-bottom: 1.25rem;
  }

  .meta,
  .struck p {
    font-size: 0.85rem;
    margin: 0.25rem 0 0.5rem;
  }

  .struck {
    margin-bottom: 1rem;
  }

  .field {
    margin-bottom: 1rem;
  }

  .field .lt-field {
    width: 100%;
  }

  .field .date {
    width: auto;
  }

  .hint {
    font-size: 0.8rem;
    margin: 0.35rem 0 0;
  }
</style>
