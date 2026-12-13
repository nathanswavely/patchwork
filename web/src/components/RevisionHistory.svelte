<script>
  import PersonName from './PersonName.svelte';
  import { api } from '../lib/api.js';
  import { formatDay } from '../lib/datetime.js';
  import DiffView from './DiffView.svelte';

  // title, body and updatedAt are the proposal as it reads now. Each revision
  // row holds the text from before its edit, so the "after" of the last one is
  // the live proposal. updatedAt only exists to reload the list when a new
  // revision is saved while this tab is open.
  let { proposalId = '', title = '', body = '', proposedBody = '', updatedAt = '' } = $props();

  let revisions = $state([]);
  let loading = $state(true);

  $effect(() => {
    updatedAt;
    if (proposalId) {
      loadRevisions();
    }
  });

  async function loadRevisions() {
    // Only the first load shows nothing: a reload after a save keeps the
    // list on screen instead of blinking it away.
    loading = revisions.length === 0;
    try {
      const res = await api(`proposals/${proposalId}/revisions`);
      revisions = res.items || [];
    } catch {
      revisions = [];
    } finally {
      loading = false;
    }
  }

  // Revision i changed revisions[i] into revisions[i + 1], or into the
  // current text for the last one.
  function afterOf(i) {
    const next = revisions[i + 1];
    return next
      ? { title: next.title, body: next.body, proposed: next.proposed_body || '' }
      : { title, body, proposed: proposedBody || '' };
  }

  function timeAgo(dateStr) {
    if (!dateStr) return '';
    const now = Date.now();
    const then = new Date(dateStr).getTime();
    const diff = now - then;
    const mins = Math.floor(diff / 60000);
    if (mins < 1) return 'just now';
    if (mins < 60) return `${mins}m ago`;
    const hours = Math.floor(mins / 60);
    if (hours < 24) return `${hours}h ago`;
    const days = Math.floor(hours / 24);
    if (days < 30) return `${days}d ago`;
    return formatDay(dateStr);
  }
</script>

<!-- A tab has to say something in every state. This rendered literally
     nothing for a proposal nobody had edited: no heading, no sentence, an
     empty panel a reader cannot tell from a page that failed to load.

     The threshold is > 0, not > 1. A row in proposal_revisions is written
     per edit (handler.CreateRevision snapshots the pre-edit text; nothing
     seeds revision 1 at creation), so `> 1` hid a proposal's only edit as
     well, and the unedited case fell through to the same nothing. -->
{#if !loading && revisions.length > 0}
  <div class="revision-history">
    <h3>Revision History</h3>
    <div class="timeline">
      {#each revisions as rev, i (rev.id)}
        {@const after = afterOf(i)}
        {@const titleChanged = rev.title !== after.title}
        {@const bodyChanged = rev.body !== after.body}
        {@const proposedChanged = (rev.proposed_body || '') !== after.proposed}
        <div class="timeline-entry">
          <div class="timeline-dot"></div>
          <div class="timeline-content">
            <span class="revision-label">Revision {rev.revision_number}{rev.change_note ? ':' : ''}</span>
            {#if rev.change_note}
              <span class="revision-note">{rev.change_note}</span>
            {/if}
            <span class="revision-meta">by <PersonName name={rev.author_name} username={rev.author_username} patchName={rev.author_patch_name} /> &middot; {timeAgo(rev.created_at)}</span>
            <details class="revision-changes">
              <summary>What changed</summary>
              {#if titleChanged}
                <p class="title-was">Title was: {rev.title}</p>
              {/if}
              {#if bodyChanged}
                <DiffView oldText={rev.body} newText={after.body} oldLabel="Before" newLabel="After" />
              {/if}
              {#if proposedChanged}
                <p class="lt-muted">The proposed document text changed.</p>
              {:else if !titleChanged && !bodyChanged}
                <p class="lt-muted">No change to the text.</p>
              {/if}
            </details>
          </div>
        </div>
      {/each}
    </div>
  </div>
{:else if !loading}
  <div class="revision-history">
    <h3>Revision History</h3>
    <p class="lt-muted">No edits yet. Any change to this proposal is recorded here.</p>
  </div>
{/if}

<style>
  .revision-history {
    margin-top: 1.5rem;
    padding-top: 1rem;
    border-top: 1px solid var(--color-border);
  }

  .revision-history h3 {
    font-size: 0.9rem;
    margin-bottom: 0.75rem;
  }

  .timeline {
    display: flex;
    flex-direction: column;
    gap: 0;
    padding-left: 0.75rem;
  }

  .timeline-entry {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    position: relative;
    padding-bottom: 0.75rem;
  }

  .timeline-entry:not(:last-child)::before {
    content: '';
    position: absolute;
    left: 4px;
    top: 12px;
    bottom: 0;
    width: 1px;
    background: var(--color-border);
  }

  .timeline-dot {
    width: 9px;
    height: 9px;
    border-radius: 50%;
    background: var(--color-primary);
    flex-shrink: 0;
    margin-top: 4px;
  }

  .timeline-content {
    font-size: 0.85rem;
    line-height: 1.4;
  }

  .revision-label {
    font-weight: 600;
    color: var(--color-text);
  }

  .revision-note {
    color: var(--color-text);
  }

  .revision-changes {
    margin-top: 0.35rem;
    font-size: 0.82rem;
  }

  .revision-changes summary {
    cursor: pointer;
    color: var(--color-text-muted);
  }

  .title-was {
    margin: 0.4rem 0;
  }

  .revision-meta {
    display: block;
    font-size: 0.78rem;
    color: var(--color-text-muted);
    margin-top: 0.1rem;
  }
</style>
