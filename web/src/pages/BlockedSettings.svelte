<script>
  import { api } from '../lib/api.js';
  import { formatDay } from '../lib/datetime.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';

  // Blocked people (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md,
  // decision 11): the reader's own list, each with Unblock. The list is
  // cursor-paged like every list, so it walks to the end.
  let people = $state([]);
  let loading = $state(true);
  let error = $state('');
  let busyId = $state('');

  $effect(() => {
    load();
  });

  async function load() {
    loading = true;
    error = '';
    try {
      const all = [];
      let after = '';
      do {
        const q = after ? `?after=${encodeURIComponent(after)}` : '';
        const data = await api(`users/me/blocked${q}`);
        all.push(...(data.items || []));
        after = data.next_cursor || '';
      } while (after);
      people = all;
    } catch (e) {
      error = e.message || 'Failed to load blocked people';
      people = [];
    } finally {
      loading = false;
    }
  }

  async function unblock(p) {
    if (busyId) return;
    busyId = p.user_id;
    try {
      await api(`users/me/blocked/${encodeURIComponent(p.user_id)}`, { method: 'DELETE' });
      people = people.filter((x) => x.user_id !== p.user_id);
      showToast(`You unblocked ${p.display_name || p.username}.`, 'success');
    } catch (e) {
      showToast(e.message || 'Could not unblock', 'error');
    } finally {
      busyId = '';
    }
  }
</script>

<div class="lt-fade-in">
  <section class="lt-section">
    <h2>Blocked people</h2>
    <p class="lt-muted" style="margin-bottom: 1rem;">
      Blocking hides what a person writes on noticeboards and under proposals, and keeps it out of your notifications. It doesn't hide proposals, votes or elections, and it doesn't hide public pages.
    </p>

    {#if loading}
      <Skeleton lines={2} height="0.9rem" />
    {:else if error}
      <p class="lt-error-text">{error}</p>
    {:else if people.length === 0}
      <p class="lt-muted">You haven't blocked anyone.</p>
    {:else}
      <ul class="blocked-list">
        {#each people as p (p.user_id)}
          <li class="lt-item blocked-row">
            <div class="lt-avatar blocked-avatar">
              {#if p.avatar_url}
                <img src={p.avatar_url} alt="" />
              {:else}
                {(p.display_name || p.username || '?')[0].toUpperCase()}
              {/if}
            </div>
            <div class="lt-item-main blocked-info">
              <span class="blocked-name">{p.display_name || p.username}</span>
              <span class="lt-muted blocked-meta">
                <a href="/users/{p.username}" onclick={(e) => { e.preventDefault(); navigate(`/users/${p.username}`); }}>@{p.username}</a>
                &middot; blocked {formatDay(p.blocked_at)}
              </span>
            </div>
            <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => unblock(p)} disabled={busyId === p.user_id}>Unblock</button>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</div>

<style>
  .blocked-list { list-style: none; padding: 0; margin: 0; }
  .blocked-avatar {
    --lt-avatar-size: 36px;
    background: var(--color-overlay);
    color: var(--color-text);
    font-weight: 700;
    display: grid;
  }
  .blocked-info { display: flex; flex-direction: column; min-width: 0; }
  .blocked-name { font-weight: 600; font-size: 0.9rem; }
  .blocked-meta { font-size: 0.8rem; }
</style>
