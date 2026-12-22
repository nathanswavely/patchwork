<script>
  // A repeating event's co-hosts, on the page of one of its dates
  // (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md).
  //
  // The "Hosted by" line above is this date's. These rows are the
  // arrangement for every date: a request the co-host's admins answer
  // once, and a way for either side to end it for every upcoming date.
  // The server sends a row only to the two patches it concerns, so this
  // draws nothing for anybody else.
  import { Check } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';

  // `mayAsk`: the viewer speaks for some patch, so the read can have
  // something for them. Everyone else is never asked about.
  let { event, mayAsk = false, onChanged } = $props();

  let links = $state([]);
  let busy = $state(false);

  async function load(seriesId) {
    try {
      const res = await api(`event-series/${seriesId}/links`);
      links = res?.links || [];
    } catch {
      links = [];
    }
  }

  $effect(() => {
    const seriesId = event?.series_id;
    if (seriesId && mayAsk) load(seriesId);
    else links = [];
  });

  async function act(l, method, path, done) {
    if (busy) return;
    busy = true;
    try {
      await api(`event-series/${event.series_id}/links/${l.node_id}${path}`, { method });
      showToast(done);
      await load(event.series_id);
      onChanged?.();
    } catch (e) {
      showToast(e.data?.error || e.message || 'Something went wrong. Please try again.', 'error');
    } finally {
      busy = false;
    }
  }
</script>

{#each links as l (l.id)}
  <div class="series-row">
    <span class="lt-muted">
      {#if l.status === 'confirmed'}
        <strong>{l.node_name}</strong> co-hosts every date
      {:else if l.viewer_side === 'owner'}
        Waiting for <strong>{l.node_name}</strong> to confirm as a co-host of every date
      {:else}
        <strong>{event.node_name}</strong> asked <strong>{l.node_name}</strong> to co-host every date
      {/if}
    </span>
    {#if l.status === 'pending' && l.viewer_side !== 'owner'}
      <button class="lt-btn lt-btn-sm" disabled={busy} onclick={() => act(l, 'POST', '/confirm', `${l.node_name} co-hosts every date`)}>
        <Check size={13} /> Confirm
      </button>
    {/if}
    {#if l.status === 'pending'}
      <button class="lt-btn lt-btn-sm lt-btn-secondary" disabled={busy} onclick={() => act(l, 'DELETE', '', 'Request removed')}>Remove</button>
    {:else}
      <button class="lt-btn lt-btn-sm lt-btn-secondary" disabled={busy} onclick={() => act(l, 'DELETE', '', `Removed ${l.node_name} from every date`)}>Remove from every date</button>
    {/if}
  </div>
{/each}

<style>
  .series-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    padding: 0.5rem 0.75rem;
    border: 1px dashed var(--color-border);
    border-radius: var(--radius);
    font-size: 0.85rem;
  }

  .series-row .lt-muted {
    color: var(--color-text-muted);
  }
</style>
