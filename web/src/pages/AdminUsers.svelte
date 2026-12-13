<script module>
  // The search survives a trip to a profile and back. Opening a person is a
  // navigation now, and returning to an emptied search box would cost the
  // admin their place in the list. Kept in memory rather than the URL: the
  // term is often somebody's email address.
  let rememberedSearch = '';
</script>

<script>
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import ErrorState from '../components/ErrorState.svelte';
  import Modal from '../components/Modal.svelte';
  import TrustScopePicker from '../components/TrustScopePicker.svelte';
  import { formatDay as formatDate } from '../lib/datetime.js';
  import { isNarrow } from '../stores/viewport.svelte.js';
  import { CaretRight, LinkSimple } from 'phosphor-svelte';
  import { creatorInviteUrl } from '../lib/creatorFlow.js';

  // This page is a directory. Everything that can be changed about a person
  // is on their profile, in the Administration card
  // (docs/adr/2026-12-03-an-account-is-administered-on-its-profile.md). The
  // table's cells used to hold every control, which made it scroll sideways
  // and let one person's list of grants stretch a row down the page.
  let narrow = $derived(isNarrow());

  let users = $state([]);
  let loading = $state(true);
  let error = $state('');
  let searchInput = $state(rememberedSearch);
  let searchQuery = $state(rememberedSearch);
  let nextCursor = $state('');
  let searchTimeout = $state(null);

  $effect(() => {
    void searchQuery;
    loadUsers();
  });

  function openProfile(u) {
    navigate(`/users/${u.username}`);
  }

  // Trust requests (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-
  // carries-its-calendar, decision 7). A request is answered, never merely
  // seen: it arrives here with the scope that was asked for already in the
  // picker, and the admin grants wider or narrower before clicking.
  let trustRequests = $state([]);
  let requestScopes = $state({});
  let requestNotes = $state({});
  let requestBusy = $state('');

  $effect(() => { loadTrustRequests(); });

  async function loadTrustRequests() {
    try {
      const data = await api('admin/trust-requests');
      const items = data.items || [];
      const scopes = {};
      const notes = {};
      for (const req of items) {
        scopes[req.id] = {
          all: req.scope === 'all',
          selected: (req.nodes || []).map((n) => ({ id: n.id, slug: n.slug, name: n.name })),
        };
        notes[req.id] = '';
      }
      requestScopes = scopes;
      requestNotes = notes;
      trustRequests = items;
    } catch {
      trustRequests = [];
    }
  }

  async function approveRequest(req) {
    const scope = requestScopes[req.id];
    if (!scope.all && scope.selected.length === 0) {
      showToast('Pick at least one patch, or every unclaimed patch.', 'error');
      return;
    }
    const body = { action: 'approve', scope: scope.all ? 'all' : 'patches' };
    if (!scope.all) body.node_ids = scope.selected.map((n) => n.id);
    requestBusy = req.id;
    try {
      await api(`admin/trust-requests/${req.id}`, { method: 'PATCH', body });
      showToast('Trust granted', 'success');
      await loadTrustRequests();
      loadUsers();
    } catch (e) {
      showToast(e.message, 'error');
    } finally {
      requestBusy = '';
    }
  }

  async function declineRequest(req) {
    requestBusy = req.id;
    try {
      await api(`admin/trust-requests/${req.id}`, {
        method: 'PATCH',
        body: { action: 'decline', note: (requestNotes[req.id] || '').trim() },
      });
      showToast('Trust request declined', 'success');
      await loadTrustRequests();
    } catch (e) {
      showToast(e.message, 'error');
    } finally {
      requestBusy = '';
    }
  }

  function handleSearch(e) {
    searchInput = e.target.value;
    if (searchTimeout) clearTimeout(searchTimeout);
    searchTimeout = setTimeout(() => {
      searchQuery = searchInput;
      rememberedSearch = searchInput;
    }, 300);
  }

  async function loadUsers(append = false) {
    if (!append) {
      loading = true;
      users = [];
      nextCursor = '';
    }
    error = '';
    try {
      const params = new URLSearchParams();
      if (searchQuery) params.set('search', searchQuery);
      if (append && nextCursor) params.set('after', nextCursor);
      const data = await api(`admin/users?${params}`);
      if (append) {
        users = [...users, ...data.items];
      } else {
        users = data.items;
      }
      nextCursor = data.next_cursor || '';
    } catch (e) {
      error = e.message;
    }
    loading = false;
  }

  // Making an invite link is the rarer errand, so it waits behind a button
  // and the people come first.
  let inviteOpen = $state(false);
  let inviteMaxUses = $state(1);
  let inviteExpiresHrs = $state(72);
  let inviteUrl = $state('');
  // The same invite with the creation form as its destination, for
  // somebody invited to start a patch (lib/creatorFlow.js). The link is
  // unchanged on the server; only where it leads after signup differs.
  let inviteForCreator = $state(false);
  let shownInviteUrl = $derived(inviteForCreator ? creatorInviteUrl(inviteUrl) : inviteUrl);
  let generatingInvite = $state(false);

  function closeInvite() {
    inviteOpen = false;
    // The link is shown once. Closing the dialog is the end of that once.
    inviteUrl = '';
    inviteForCreator = false;
  }

  async function generateInvite() {
    generatingInvite = true;
    inviteUrl = '';
    try {
      const data = await api('auth/invite-link', {
        method: 'POST',
        body: {
          max_uses: Number(inviteMaxUses) || 1,
          expires_in_hours: Number(inviteExpiresHrs) || 0,
        },
      });
      inviteUrl = data.url;
    } catch (e) {
      showToast(e.message, 'error');
    } finally {
      generatingInvite = false;
    }
  }

  async function copyInviteUrl() {
    try {
      await navigator.clipboard.writeText(shownInviteUrl);
      showToast('Invite link copied', 'success');
    } catch {
      showToast('Could not copy. Select the link and copy it manually.', 'error');
    }
  }
</script>

<!-- What a person's trust reaches, in a word. The grants themselves are on
     their profile. -->
{#snippet trustSummary(u)}
  {@const grants = u.trusted_nodes || []}
  {#if u.trusted_contributor}
    Quilt-wide
  {:else if grants.length === 1}
    {grants[0].name}
  {:else if grants.length > 1}
    {grants.length} patches
  {/if}
{/snippet}

<!-- Only what is not the default: most people are active members, and a
     column saying so on every row says nothing. -->
{#snippet standing(u)}
  {#if u.role === 'admin'}
    <span class="lt-pill">Admin</span>
  {/if}
  {#if u.suspended_at}
    <span class="lt-pill lt-tone-error">Suspended</span>
  {/if}
{/snippet}

<div class="lt-fade-in">
  <div class="page-header">
    <h1>Users</h1>
    <button class="lt-btn lt-btn-secondary" onclick={() => { inviteOpen = true; }}>
      <LinkSimple size={16} weight="bold" />
      Invite someone
    </button>
  </div>

  {#if trustRequests.length > 0}
    <section class="requests-section lt-card">
      <h2>Trust requests</h2>
      <p class="lt-muted">
        People asking to add events on unclaimed patches without review. Grant
        the scope you judge right, wider or narrower than the one asked for.
      </p>
      <div class="request-list">
        {#each trustRequests as req (req.id)}
          <div class="request">
            <div class="request-head">
              <a
                href="/users/{req.user.username}"
                class="user-link"
                onclick={(e) => { e.preventDefault(); navigate(`/users/${req.user.username}`); }}
              >{req.user.display_name || req.user.username}</a>
              <span class="lt-muted">@{req.user.username}</span>
              <span class="lt-muted">{formatDate(req.created_at)}</span>
            </div>
            {#if req.message}
              <p class="request-message">{req.message}</p>
            {/if}
            <TrustScopePicker
              bind:all={requestScopes[req.id].all}
              bind:selected={requestScopes[req.id].selected}
              disabled={requestBusy === req.id}
              label="Asked for"
            />
            <label class="request-note" for="trust-note-{req.id}">Note to the requester (optional)</label>
            <textarea
              class="lt-field"
              id="trust-note-{req.id}"
              rows="2"
              placeholder="Sent with a decline"
              bind:value={requestNotes[req.id]}
            ></textarea>
            <div class="request-actions">
              <button
                class="lt-btn lt-btn-primary lt-btn-sm"
                disabled={requestBusy === req.id}
                onclick={() => approveRequest(req)}
              >Approve</button>
              <button
                class="lt-btn lt-btn-secondary lt-btn-sm"
                disabled={requestBusy === req.id}
                onclick={() => declineRequest(req)}
              >Decline</button>
            </div>
          </div>
        {/each}
      </div>
    </section>
  {/if}

  <div class="search-bar">
    <input
      class="lt-field"
      type="search"
      placeholder="Search by name or email..."
      value={searchInput}
      oninput={handleSearch}
    />
  </div>

  {#if loading}
    <Skeleton lines={5} />
  {:else if error}
    <ErrorState message={error} retry={() => loadUsers()} />
  {:else if users.length === 0}
    <p class="lt-muted" style="text-align: center; padding: 2rem 0;">No users found.</p>
  {:else if narrow}
    <!-- A phone: one row per person, each a link to their profile. -->
    <ul class="user-list">
      {#each users as u (u.id)}
        <li class="user-item" class:suspended={u.suspended_at}>
          <a
            href="/users/{u.username}"
            class="user-row"
            onclick={(e) => { e.preventDefault(); openProfile(u); }}
          >
            <span class="user-row-text">
              <span class="user-row-name">{u.display_name || u.username}</span>
              <span class="lt-muted user-row-handle">@{u.username}</span>
            </span>
            <span class="user-row-chips">
              {@render standing(u)}
              {#if u.trusted_contributor || (u.trusted_nodes || []).length > 0}
                <span class="lt-pill lt-tone-primary">Trusted</span>
              {/if}
            </span>
            <span class="user-row-caret"><CaretRight size={14} weight="bold" /></span>
          </a>
        </li>
      {/each}
    </ul>
  {:else}
    <div class="lt-table-wrap">
      <table class="lt-table users-table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Email</th>
            <th>Trusted</th>
            <th>Joined</th>
          </tr>
        </thead>
        <tbody>
          {#each users as u (u.id)}
            <!-- The whole row opens the profile for a pointer. The name is
                 the link a keyboard or a screen reader follows. -->
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
            <tr class:suspended={u.suspended_at} onclick={() => openProfile(u)}>
              <td>
                <a
                  href="/users/{u.username}"
                  class="person-name"
                  onclick={(e) => { e.preventDefault(); e.stopPropagation(); openProfile(u); }}
                >{u.display_name || u.username}</a>
                {@render standing(u)}
                <span class="lt-muted person-handle">@{u.username}</span>
              </td>
              <td class="email-cell" class:lt-muted={!u.email}>{u.email || 'No email'}</td>
              <td>{@render trustSummary(u)}</td>
              <td class="lt-muted">{formatDate(u.created_at)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  {#if !loading && !error && nextCursor}
    <div style="text-align: center; padding: 1rem 0;">
      <button class="lt-btn lt-btn-secondary" onclick={() => loadUsers(true)}>Load more</button>
    </div>
  {/if}
</div>

<Modal open={inviteOpen} label="Invite someone" onClose={closeInvite}>
  <h2 class="invite-title">Invite someone</h2>
  <p class="lt-muted">
    Generate a link to invite someone to this Patchwork. Share it wherever your community talks: a message, a flyer, word of mouth.
  </p>
  <form class="invite-form" onsubmit={(e) => { e.preventDefault(); generateInvite(); }}>
    <label>
      Max uses
      <input class="lt-field" type="number" min="1" max="100" bind:value={inviteMaxUses} />
    </label>
    <label>
      Expires in (hours, 0 = never)
      <input class="lt-field" type="number" min="0" max="8760" bind:value={inviteExpiresHrs} />
    </label>
    <button type="submit" class="lt-btn lt-btn-primary" disabled={generatingInvite}>
      {generatingInvite ? 'Generating...' : 'Generate invite link'}
    </button>
  </form>
  {#if inviteUrl}
    <div class="invite-result">
      <input class="lt-field" type="text" readonly value={shownInviteUrl} onfocus={(e) => e.target.select()} />
      <button class="lt-btn lt-btn-secondary" onclick={copyInviteUrl}>Copy</button>
    </div>
    <label class="invite-creator">
      <input type="checkbox" bind:checked={inviteForCreator} />
      They're coming to start a patch
    </label>
    <p class="lt-muted invite-note">
      This link is shown once, so copy it now. Anyone with it can create an account.
    </p>
  {/if}
</Modal>

<style>
  .page-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    padding: 1.5rem 0 1rem;
  }

  .requests-section {
    margin-bottom: 1.5rem;
    padding: 1.25rem;
  }

  .requests-section h2 {
    font-size: 1rem;
    margin-bottom: 0.25rem;
  }

  .requests-section .lt-muted {
    font-size: 0.82rem;
  }

  .request-list {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
    margin-top: 0.9rem;
  }

  .request {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border);
  }

  .request:first-child {
    padding-top: 0;
    border-top: none;
  }

  .request-head {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 0.5rem;
    font-size: 0.88rem;
  }

  .request-head .lt-muted {
    font-size: 0.78rem;
  }

  .request-message {
    font-size: 0.85rem;
    color: var(--color-text-muted);
    margin: 0;
  }

  .request-note {
    font-size: 0.78rem;
    font-weight: 500;
  }

  .request textarea {
    max-width: 420px;
  }

  .request-actions {
    display: flex;
    gap: 0.5rem;
  }

  .invite-title {
    font-size: 1.1rem;
    margin: 0 0 0.25rem;
  }

  .invite-form {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.75rem;
    margin-top: 0.75rem;
  }

  .invite-form label {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }

  .invite-form input {
    width: 10rem;
  }

  .invite-result {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.75rem;
  }

  .invite-result input {
    flex: 1;
    min-width: 0;
    font-family: monospace;
    font-size: 0.85rem;
  }

  .invite-creator {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.75rem;
    font-size: 0.9rem;
  }

  .invite-note {
    margin-top: 0.4rem;
    font-size: 0.8rem;
  }

  .search-bar {
    margin-bottom: 1rem;
  }

  .search-bar input {
    width: 100%;
    max-width: 400px;
  }

  /* .lt-table-wrap and .lt-table are Liquid Textile's table. */
  .lt-table tr.suspended {
    opacity: 0.7;
  }

  .users-table tbody tr {
    cursor: pointer;
  }

  .users-table tbody tr:hover td {
    background: var(--lt-color-overlay);
  }

  .person-name {
    font-weight: 500;
    color: var(--color-text);
    text-decoration: none;
  }

  .users-table tbody tr:hover .person-name,
  .person-name:hover {
    color: var(--color-primary);
    text-decoration: underline;
  }

  .person-name + .lt-pill {
    margin-left: 0.35rem;
  }

  .person-handle {
    display: block;
    font-size: 0.8rem;
  }

  .email-cell {
    overflow-wrap: anywhere;
  }

  .user-link {
    color: var(--color-text);
    text-decoration: none;
  }

  .user-link:hover {
    color: var(--color-primary);
    text-decoration: underline;
  }

  /* ---- The phone list: a row per person ---- */
  .user-list {
    list-style: none;
    margin: 0;
    padding: 0;
    border-top: 1px solid var(--color-border);
  }

  .user-item {
    border-bottom: 1px solid var(--color-border);
  }

  .user-item.suspended .user-row-text {
    opacity: 0.7;
  }

  .user-row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    min-height: 56px;
    padding: 0.6rem 0.25rem;
    color: var(--color-text);
    text-decoration: none;
  }

  .user-row-text {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
  }

  .user-row-name {
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .user-row-handle {
    font-size: 0.8rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .user-row-chips {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 0.25rem;
    flex-shrink: 0;
    max-width: 50%;
  }

  .user-row-caret {
    display: flex;
    color: var(--color-text-muted);
  }
</style>
