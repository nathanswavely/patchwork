<script>
  /**
   * The logo queue (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md), a
   * Review section of the admin panel
   * (docs/adr/2026-09-17-an-admin-tab-answers-one-question.md). A logo a
   * patch's admins uploaded is shown to nobody else until it is approved
   * here. Declining removes it and its bytes; the patch may send another.
   */
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { adminInboxChanged } from '../stores/adminInbox.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import ErrorState from '../components/ErrorState.svelte';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import PatchLogo from '../components/PatchLogo.svelte';

  let items = $state([]);
  let loading = $state(true);
  let error = $state('');
  let deciding = $state('');

  async function load() {
    loading = true;
    error = '';
    try {
      items = (await api('admin/logos'))?.items || [];
    } catch (e) {
      error = e.message;
    }
    loading = false;
  }

  async function decide(item, action) {
    deciding = item.node_id;
    try {
      await api(`admin/logos/${item.node_id}`, { method: 'PATCH', body: { action, version: item.version } });
      adminInboxChanged();
      showToast(action === 'approve' ? 'Logo approved' : 'Logo declined', 'success');
      await load();
    } catch (e) {
      showToast(e.message || 'Failed to decide', 'error');
    } finally {
      deciding = '';
    }
  }

  function handleNav(e, path) {
    e.preventDefault();
    navigate(path);
  }

  function kb(bytes) {
    return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  }

  $effect(() => { load(); });
</script>

<div class="admin-logos">
  <h1>Logos</h1>
  <p class="lt-muted intro">
    Logos patch admins uploaded. Each shows only to its patch's admins until
    you approve it. Declining removes it.
  </p>

  {#if loading}
    <Skeleton rows={3} />
  {:else if error}
    <ErrorState message={error} onRetry={load} />
  {:else if items.length === 0}
    <p class="lt-muted">No logos waiting.</p>
  {:else}
    <ul class="logo-list">
      {#each items as item (item.node_id)}
        <li class="logo-row lt-card">
          <PatchLogo logo={item} name={item.name} size={72} />
          <div class="logo-main">
            <a href="/patches/{item.slug}" onclick={(e) => handleNav(e, `/patches/${item.slug}`)}>{item.name}</a>
            <span class="lt-muted logo-meta">{kb(item.bytes)}</span>
          </div>
          <div class="logo-actions">
            <button
              class="lt-btn lt-btn-primary lt-btn-sm"
              onclick={() => decide(item, 'approve')}
              disabled={deciding === item.node_id}
            >Approve</button>
            <ConfirmAction
              label="Decline"
              confirmLabel="Decline"
              variant="danger"
              onConfirm={() => decide(item, 'remove')}
            />
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .admin-logos {
    max-width: var(--pw-measure);
  }

  h1 {
    margin-bottom: 0.25rem;
  }

  .intro {
    font-size: 0.85rem;
    margin-bottom: 1.25rem;
  }

  .logo-list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .logo-row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    align-items: center;
  }

  .logo-main {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
    flex: 1;
  }

  .logo-meta {
    font-size: 0.75rem;
  }

  .logo-actions {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }
</style>
