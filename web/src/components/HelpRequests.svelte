<script>
  // "Lend a hand", Requests: the requests for help a coordinator answers
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
  // The server sends only what this viewer coordinates, a patch admin all
  // of it, with a count of each state beside the rows.
  //
  // The list is paged, so it is read a page at a time and "More" carries
  // next_cursor back. A row opens the request's own page, where it is
  // reviewed and people are put on it.
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { Plus } from 'phosphor-svelte';
  import GlimpseRow from './GlimpseRow.svelte';
  import SegmentedControl from './SegmentedControl.svelte';
  import { LIST_STATES, listLabel, rowDetail, stateWord, whoFor } from '../lib/helpRequests.js';

  let { slug = '', node = null } = $props();

  const PAGE = 50;

  let state = $state('received');
  let items = $state([]);
  let nextCursor = $state('');
  let counts = $state({});
  let loading = $state(true);
  let loadingMore = $state(false);
  let failed = $state(false);

  $effect(() => {
    if (slug) load(state);
  });

  function query(which, after = '') {
    const q = new URLSearchParams({ state: which, limit: String(PAGE) });
    if (after) q.set('after', after);
    return q;
  }

  async function load(which) {
    loading = true;
    failed = false;
    try {
      const data = await api(`nodes/${slug}/help/requests?${query(which)}`);
      if (which !== state) return;
      items = data?.items || [];
      nextCursor = data?.next_cursor || '';
      counts = data?.counts || {};
    } catch {
      if (which === state) failed = true;
    } finally {
      if (which === state) loading = false;
    }
  }

  async function loadMore() {
    if (loadingMore || !nextCursor) return;
    loadingMore = true;
    const which = state;
    try {
      const data = await api(`nodes/${slug}/help/requests?${query(which, nextCursor)}`);
      if (which !== state) return;
      items = [...items, ...(data?.items || [])];
      nextCursor = data?.next_cursor || '';
    } catch (e) {
      showToast(e.message || 'Could not load more', 'error');
    } finally {
      loadingMore = false;
    }
  }

  function title(item) {
    const who = whoFor(item, node?.name || '');
    return who ? `${item.kind_name} for ${who}` : item.kind_name;
  }

  function detail(item) {
    const parts = [];
    if (state === 'all') parts.push(stateWord(item.state));
    const rest = rowDetail(item, node?.timezone);
    if (rest) parts.push(rest);
    if (item.state === 'open' && item.unfilled) parts.push('Needs people');
    return parts.join(' · ');
  }
</script>

<div class="bar">
  <SegmentedControl
    label="Requests"
    value={state}
    options={LIST_STATES.map((s) => ({ value: s, label: listLabel(s, counts) }))}
    onchange={(v) => { state = v; }}
  />
  <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => navigate(`/patches/${slug}/help/new`)}>
    <Plus size={14} weight="bold" /> Add
  </button>
</div>

{#if failed}
  <p class="lt-error-text">Could not load this.</p>
  <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(state)}>Try again</button>
{:else if loading}
  <p class="lt-muted">Loading...</p>
{:else if items.length === 0}
  <p class="lt-muted">None.</p>
{:else}
  <ul class="rows lt-card">
    {#each items as item (item.id)}
      <li>
        <GlimpseRow href={`/patches/${slug}/help/${item.id}`} title={title(item)} detail={detail(item)} />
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
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem 0.75rem;
    margin-bottom: 1rem;
  }

  .rows {
    list-style: none;
    margin: 0;
    padding: 0.35rem;
  }

  .rows li + li { border-top: 1px solid var(--color-border); }

  .more { margin-top: 0.75rem; }
</style>
