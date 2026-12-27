<script>
  // "Lend a hand", Volunteers: the asks a coordinator answers
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 4). The server sends one row per person, kind and area,
  // limited to the areas this viewer's grants cover (a patch admin sees
  // them all), and the page draws one card per person and kind
  // (asksByPerson): who they are and what they answered once, and each
  // area as a row with its own yes and no, since a coordinator may say yes
  // to one area and no to another.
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
  import { answerConfirm, countsAfter, asksByPerson, peopleCounts } from '../lib/helpVolunteer.js';
  import { contactLine } from '../lib/helpContact.js';

  let { slug = '', volunteering = null } = $props();

  const PAGE = 50;

  let status = $state('pending');
  let items = $state([]);
  let nextCursor = $state('');
  let counts = $state({ pending: 0, active: 0 });
  // Whether the server said how many people the counts are, not only rows.
  let countsArePeople = $state(false);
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
      readCounts(data);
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
      // Answered, it belongs to the other list or to none. A yes made the
      // person a member, which their other rows should say.
      items = items
        .filter((i) => i.id !== item.id)
        .map((i) => (verdict === 'approve' && i.user_id === item.user_id ? { ...i, is_member: true } : i));
      // A count of people cannot be worked out from one row's answer, so it
      // is read again; a count of rows can.
      if (countsArePeople) recount();
      else counts = countsAfter(counts, item, verdict);
      showToast(verdict === 'approve' ? 'Approved' : item.status === 'active' ? 'Ended' : 'Declined', 'success');
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
    } finally {
      answering = new Set([...answering].filter((id) => id !== item.id));
    }
  }

  function readCounts(data) {
    const people = peopleCounts(data?.counts);
    countsArePeople = people.exact;
    counts = { pending: people.pending, active: people.active };
  }

  // limit=1: only the counts are read, which the server makes across the
  // whole list.
  async function recount() {
    try {
      readCounts(await api(`nodes/${slug}/help/volunteers?status=${status}&limit=1`));
    } catch {
      // The counts stay as they were until the list is next read.
    }
  }

  function personHref(item) {
    return `/users/${encodeURIComponent(item.username)}`;
  }

  let cards = $derived(asksByPerson(items, volunteering?.areas));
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
    {#each cards as card (card.key)}
      <li class="lt-card row">
        <div class="who">
          <a
            href={personHref(card)}
            class="name"
            onclick={(e) => { e.preventDefault(); navigate(personHref(card)); }}
          >{card.display_name || card.username}</a>
          <span class="lt-tag">{card.is_member ? 'Member' : 'Not a member'}</span>
          {#if card.paused}<span class="lt-tag">Paused</span>{/if}
          {#if card.kind_closed}<span class="lt-tag">Not taking new volunteers</span>{/if}
        </div>
        <p class="lt-muted where">{card.kind_name}</p>
        {#if card.contact}<p class="reach">{contactLine(card)}</p>{/if}

        {#if card.answers.some((a) => a.answer)}
          <dl class="answers">
            {#each card.answers as a}
              {#if a.answer}
                <dt>{a.prompt}</dt>
                <dd>{a.answer}</dd>
              {/if}
            {/each}
          </dl>
        {/if}

        <ul class="areas">
          {#each card.rows as item (item.id)}
            {@const confirmApprove = answerConfirm(item, 'approve')}
            {@const confirmDecline = answerConfirm(item, 'decline')}
            {@const busy = answering.has(item.id)}
            <li class="area">
              <span class="area-said">
                {#if item.area_name}<span class="area-name">{item.area_name}</span>{/if}
                {#if item.declined_before}<span class="lt-tag">Declined before</span>{/if}
              </span>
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
                    label="End"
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
  .reach { margin: 0; font-size: 0.92rem; overflow-wrap: anywhere; }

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

  .areas {
    list-style: none;
    margin: 0.2rem 0 0;
    padding: 0;
  }

  .area {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.4rem 0.75rem;
    padding: 0.45rem 0;
    border-top: 1px solid var(--color-border);
  }

  .area-name { font-weight: 500; overflow-wrap: anywhere; }
  .area-said { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem; }

  .more { margin-top: 0.75rem; }
</style>
