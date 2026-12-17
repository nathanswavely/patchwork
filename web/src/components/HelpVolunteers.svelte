<script>
  // "Lend a hand", Volunteers: the asks a coordinator answers
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 4). One row per person, kind and area, limited by the server to
  // the areas this viewer's grants cover; a patch admin sees them all.
  //
  // The list is paged, so it is read a page at a time and "More" carries
  // next_cursor back. The counts ride beside the rows and cover the whole
  // list.
  //
  // A kind that stops taking asks keeps its approved volunteers here, marked
  // as not taking new ones, and they can still be ended.
  //
  // The yes carries membership, so approving somebody who is not a member
  // asks first and says so. Ending an approval asks first too. A no to an
  // ask that is waiting does not: they may ask again.
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import ConfirmAction from './ConfirmAction.svelte';
  import SegmentedControl from './SegmentedControl.svelte';
  import { answerConfirm, countsAfter } from '../lib/helpVolunteer.js';

  let { slug = '' } = $props();

  const PAGE = 50;

  let status = $state('pending');
  let items = $state([]);
  let nextCursor = $state('');
  let counts = $state({ pending: 0, active: 0 });
  let loading = $state(true);
  let loadingMore = $state(false);
  let failed = $state(false);
  // Row ids with an answer on its way.
  let answering = $state(new Set());

  $effect(() => {
    if (slug) load(status);
  });

  function query(which, after = '') {
    const q = new URLSearchParams({ status: which, limit: String(PAGE) });
    if (after) q.set('after', after);
    return q;
  }

  async function load(which) {
    loading = true;
    failed = false;
    try {
      const data = await api(`nodes/${slug}/help/volunteers?${query(which)}`);
      if (which !== status) return;
      items = data?.items || [];
      nextCursor = data?.next_cursor || '';
      counts = { pending: data?.counts?.pending || 0, active: data?.counts?.active || 0 };
    } catch {
      if (which === status) failed = true;
    } finally {
      if (which === status) loading = false;
    }
  }

  async function loadMore() {
    if (loadingMore || !nextCursor) return;
    loadingMore = true;
    const which = status;
    try {
      const data = await api(`nodes/${slug}/help/volunteers?${query(which, nextCursor)}`);
      if (which !== status) return;
      items = [...items, ...(data?.items || [])];
      nextCursor = data?.next_cursor || '';
    } catch (e) {
      showToast(e.message || 'Could not load more', 'error');
    } finally {
      loadingMore = false;
    }
  }

  async function answer(item, verdict) {
    if (answering.has(item.id)) return;
    answering = new Set([...answering, item.id]);
    try {
      await api(`nodes/${slug}/help/volunteer-areas/${item.id}/answer`, {
        method: 'POST',
        body: { answer: verdict },
      });
      // Answered, it belongs to the other list or to none.
      items = items.filter((i) => i.id !== item.id);
      counts = countsAfter(counts, item, verdict);
      showToast(verdict === 'approve' ? 'Approved' : 'Declined', 'success');
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
    } finally {
      answering = new Set([...answering].filter((id) => id !== item.id));
    }
  }

  function personHref(item) {
    return `/users/${encodeURIComponent(item.username)}`;
  }

  function where(item) {
    return item.area_name ? `${item.kind_name} · ${item.area_name}` : item.kind_name;
  }
</script>

<div class="lists">
  <SegmentedControl
    label="Volunteers"
    value={status}
    options={[
      { value: 'pending', label: `Waiting (${counts.pending})` },
      { value: 'active', label: `Approved (${counts.active})` },
    ]}
    onchange={(v) => { status = v; }}
  />
</div>

{#if loading}
  <p class="lt-muted">Loading...</p>
{:else if failed}
  <p class="lt-error-text">Could not load this.</p>
  <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(status)}>Try again</button>
{:else if items.length === 0}
  <p class="lt-muted">None yet.</p>
{:else}
  <ul class="rows">
    {#each items as item (item.id)}
      {@const confirmApprove = answerConfirm(item, 'approve')}
      {@const confirmDecline = answerConfirm(item, 'decline')}
      {@const busy = answering.has(item.id)}
      <li class="lt-card row">
        <div class="who">
          <a
            href={personHref(item)}
            class="name"
            onclick={(e) => { e.preventDefault(); navigate(personHref(item)); }}
          >{item.display_name || item.username}</a>
          <span class="lt-tag">{item.is_member ? 'Member' : 'Not a member'}</span>
          {#if item.paused}<span class="lt-tag">Paused</span>{/if}
          {#if item.kind_closed}<span class="lt-tag">Not taking new volunteers</span>{/if}
        </div>
        <p class="lt-muted where">{where(item)}</p>

        {#if (item.answers || []).some((a) => a.answer)}
          <dl class="answers">
            {#each item.answers as a}
              {#if a.answer}
                <dt>{a.prompt}</dt>
                <dd>{a.answer}</dd>
              {/if}
            {/each}
          </dl>
        {/if}

        <div class="lt-actions">
          {#if item.status === 'pending'}
            {#if confirmApprove}
              <ConfirmAction
                label="Approve"
                prompt={confirmApprove.prompt}
                confirmLabel={confirmApprove.confirmLabel}
                disabled={busy}
                onConfirm={() => answer(item, 'approve')}
              />
            {:else}
              <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" disabled={busy} onclick={() => answer(item, 'approve')}>
                Approve
              </button>
            {/if}
          {/if}
          {#if confirmDecline}
            <ConfirmAction
              label="Decline"
              prompt={confirmDecline.prompt}
              confirmLabel={confirmDecline.confirmLabel}
              variant="danger"
              disabled={busy}
              onConfirm={() => answer(item, 'decline')}
            />
          {:else}
            <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" disabled={busy} onclick={() => answer(item, 'decline')}>
              Decline
            </button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>

  {#if nextCursor}
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm more" disabled={loadingMore} onclick={loadMore}>
      {loadingMore ? 'Loading...' : 'More'}
    </button>
  {/if}
{/if}

<style>
  .lists { margin-bottom: 1rem; }

  .rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .row {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .who {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }

  .name { font-weight: 600; overflow-wrap: anywhere; }
  .where { margin: 0; font-size: 0.88rem; overflow-wrap: anywhere; }

  .answers { margin: 0; font-size: 0.9rem; }
  .answers dt { font-weight: 500; margin-top: 0.3rem; overflow-wrap: anywhere; }
  .answers dd { margin: 0; white-space: pre-line; overflow-wrap: anywhere; }

  .more { margin-top: 0.75rem; }
</style>
