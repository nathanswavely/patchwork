<script>
  // "Lend a hand", Your help: the requests a volunteer was put on
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
  // decision 9). Each is read as the server allows: with no name or address
  // until they accept. The read is the newest hundred, not paged.
  import { api } from '../lib/api.js';
  import GlimpseRow from './GlimpseRow.svelte';
  import { rowDetail, stateWord } from '../lib/helpRequests.js';

  let { slug = '', node = null } = $props();

  let items = $state(null);
  let failed = $state(false);

  $effect(() => {
    if (slug) load(slug);
  });

  async function load(asked) {
    failed = false;
    try {
      const data = await api(`nodes/${asked}/help/requests/mine`);
      if (asked === slug) items = data?.helping || [];
    } catch {
      if (asked === slug) failed = true;
    }
  }

  function word(item) {
    if (item.state !== 'open') return stateWord(item.state);
    if (item.my_help?.given) return 'Given';
    return item.my_help?.accepted ? 'Accepted' : 'Waiting for your answer';
  }

  function detail(item) {
    const rest = rowDetail(item, node?.timezone);
    return rest ? `${word(item)} · ${rest}` : word(item);
  }
</script>

{#if failed}
  <p class="lt-error-text">Could not load this.</p>
  <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(slug)}>Try again</button>
{:else if !items}
  <p class="lt-muted">Loading...</p>
{:else if items.length === 0}
  <p class="lt-muted">Nothing yet.</p>
{:else}
  <ul class="rows lt-card">
    {#each items as item (item.id)}
      <li>
        <GlimpseRow href={`/patches/${slug}/help/${item.id}`} title={item.kind_name} detail={detail(item)} />
      </li>
    {/each}
  </ul>
{/if}

<style>
  .rows {
    list-style: none;
    margin: 0;
    padding: 0.35rem;
  }

  .rows li + li { border-top: 1px solid var(--color-border); }
</style>
