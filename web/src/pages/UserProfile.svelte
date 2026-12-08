<script>
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { getUser, isAdmin } from '../stores/auth.svelte.js';
  import ReportButton from '../components/ReportButton.svelte';
  import BlockButton from '../components/BlockButton.svelte';
  import { showToast } from '../stores/toast.svelte.js';
  import UserAdminCard from '../components/UserAdminCard.svelte';
  import MovedNotice from '../components/MovedNotice.svelte';
  import ContactItems from '../components/ContactItems.svelte';
  import { formatMonth as formatDate } from '../lib/datetime.js';
  import { httpHref, linkHost } from '../lib/links.js';

  let { username = '' } = $props();

  let profile = $state(null);
  let loading = $state(true);
  let error = $state('');

  let isSelf = $derived(getUser()?.username === username);
  // What this person shares with a patch the viewer is also in (docs/adr/083).
  // The server decides — the page renders whatever came back and nothing more.
  // It deliberately never says which patch an item came through: that
  // membership may be private or hidden, and naming it would put on the
  // profile what docs/adr/006 keeps off it.
  let contact = $derived(profile?.contact || []);

  let adminOf = $derived((profile?.memberships || []).filter((m) => m.role === 'admin'));
  // What this person brought to the quilt (docs/adr/2026-12-05-credit-is-for-
  // adding-never-for-owning.md). A list and never a number: nothing here
  // counts, and a long list folds to its first twelve.
  const ADDED_FOLD = 12;
  let showAllAdded = $state(false);
  let addedPatches = $derived(profile?.added_patches || []);
  let addedShown = $derived(showAllAdded ? addedPatches : addedPatches.slice(0, ADDED_FOLD));
  let memberOf = $derived((profile?.memberships || []).filter((m) => m.role === 'member'));

  // An instance admin administers an account here
  // (docs/adr/2026-12-03-an-account-is-administered-on-its-profile.md). The
  // admin row is a second read from an admin-only endpoint, never fields on
  // the public profile, so nothing an admin acts on is in a response a
  // visitor can ask for.
  let viewerIsAdmin = $derived(isAdmin());
  let adminRow = $state(null);
  let suspended = $derived(!!adminRow?.suspended_at);

  $effect(() => {
    // Re-read when the viewer's role arrives: the session is checked after
    // the first paint, and an admin who opened this page cold would
    // otherwise get the public page and no card.
    void viewerIsAdmin;
    if (username) loadProfile();
  });

  async function loadProfile() {
    loading = true;
    error = '';
    const name = encodeURIComponent(username);
    // The admin row first, for an admin: it says whether the account is
    // suspended, and a suspended account's public profile is a 404 for
    // everyone. Asking for it anyway would put a red line in the console of
    // a page that is working. (A cold load still asks once: the first pass
    // runs before the session check has said who is looking.)
    let row = null;
    if (viewerIsAdmin) {
      try { row = await api(`admin/users/by-username/${name}`); } catch { row = null; }
    }
    adminRow = row;
    if (row?.suspended_at) {
      // The page that suspended somebody has to be able to lift it. The
      // header is drawn from the admin row; the public sections stay empty,
      // as they are for everyone else.
      profile = {
        id: row.id,
        username: row.username,
        display_name: row.display_name,
        bio: row.bio,
        avatar_url: row.avatar_url,
        created_at: row.created_at,
        memberships: [],
        links: [],
        contact: [],
      };
    } else {
      try {
        profile = await api(`users/${name}`);
      } catch (e) {
        error = e.message || 'Failed to load profile';
        profile = null;
      }
    }
    loading = false;
  }

  // Lifting a block is here, on the person's page, and in Settings →
  // Blocked people. It restores everything at once: nothing was removed.
  let unblocking = $state(false);
  async function unblock() {
    if (unblocking || !profile?.id) return;
    unblocking = true;
    try {
      await api(`users/me/blocked/${encodeURIComponent(profile.id)}`, { method: 'DELETE' });
      await loadProfile();
    } catch (e) {
      showToast(e.message || 'Could not unblock', 'error');
    } finally {
      unblocking = false;
    }
  }

  // A stored address becomes an href only through httpHref
  // (web/src/lib/links.js): the server refuses anything but http(s) and
  // drops old rows on read, and this holds the same rule at the href.
  let profileLinks = $derived(
    (profile?.links || [])
      .map((l) => ({ href: httpHref(l.url), text: l.label || linkHost(l.url) }))
      .filter((l) => l.href)
  );

</script>

<div class="profile">
  {#if loading}
    <div class="profile-loading">
      <div class="skel skel-avatar"></div>
      <div class="skel" style="width: 200px; height: 28px; margin: 12px auto 0;"></div>
      <div class="skel" style="width: 160px; height: 16px; margin: 8px auto 0;"></div>
    </div>
  {:else if error}
    <div class="profile-error">
      <h2>Person not found</h2>
      <p class="lt-muted">{error}</p>
      <a href="/" class="lt-btn lt-btn-secondary" onclick={(e) => { e.preventDefault(); navigate('/'); }}>Back to Quilt</a>
    </div>
  {:else if profile}
    <!-- Header -->
    <div class="profile-header">
      <div class="lt-avatar profile-avatar">
        {#if profile.avatar_url}
          <img src={profile.avatar_url} alt="" />
        {:else}
          {(profile.display_name || profile.username || '?')[0].toUpperCase()}
        {/if}
      </div>
      <h1 class="profile-name">{profile.display_name || profile.username}</h1>
      <p class="profile-username lt-muted">@{profile.username} &middot; here since {formatDate(profile.created_at)}</p>
      {#if profile.bio}
        <p class="profile-bio">{profile.bio}</p>
      {/if}
      <!-- Where this person went (docs/adr/090). Their own pointer, set at
           account settings, independent of any patch they belong to. -->
      {#if profile.moved_to}
        <MovedNotice url={profile.moved_to} subject="person" />
      {/if}
      {#if isSelf}
        <a href="/settings" class="lt-btn lt-btn-secondary btn-edit" onclick={(e) => { e.preventDefault(); navigate('/settings'); }}>
          Edit profile
        </a>
      {:else if profile.id}
        <div class="profile-report">
          <ReportButton entityType="user" entityId={profile.id} entityName={profile.display_name || profile.username} />
          {#if profile.blocked_by_viewer}
            <span class="lt-muted blocked-note">You blocked {profile.display_name || profile.username}.</span>
            <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={unblock} disabled={unblocking}>Unblock</button>
          {:else}
            <BlockButton userId={profile.id} name={profile.display_name || profile.username} onBlocked={loadProfile} />
          {/if}
        </div>
      {/if}
    </div>

    {#if adminRow}
      {#if suspended}
        <p class="lt-callout lt-tone-warning suspended-note">
          Suspended. Only instance admins can open this profile.
        </p>
      {/if}
      <!-- Keyed by the person: a role picked but not confirmed, or an email
           half typed, belongs to the profile it was started on and must not
           follow the admin to the next one. -->
      {#key adminRow.id}
        <UserAdminCard
          user={adminRow}
          {isSelf}
          onChange={(changes) => { adminRow = { ...adminRow, ...changes }; }}
        />
      {/key}
    {/if}

    <!-- What this person shares with the rooms you are both in (docs/adr/083).
         Absent entirely for a visitor who shares none: an empty heading would
         tell the internet a card exists. -->
    {#if contact.length > 0}
      <section class="profile-section">
        <h3 class="section-title">Reach {profile.display_name || profile.username}</h3>
        <p class="lt-muted contact-why">
          {isSelf
            ? 'What the people you organize with can see. Each item is here because you gave it to a patch you share with them.'
            : 'Shared with people they organize with. You can see this because you are in a patch they gave it to.'}
        </p>
        <ContactItems items={contact} />
      </section>
    {/if}

    <!-- Links -->
    {#if profileLinks.length > 0}
      <section class="profile-section">
        <h3 class="section-title">Links</h3>
        <div class="link-list">
          {#each profileLinks as link}
            <a href={link.href} class="about-link" target="_blank" rel="noopener">
              {link.text}
            </a>
          {/each}
        </div>
      </section>
    {/if}

    <!-- Patches: the contributor ladder, legible (docs/adr/006) -->
    {#if adminOf.length > 0}
      <section class="profile-section">
        <h3 class="section-title">Runs</h3>
        <div class="patch-list">
          {#each adminOf as m (m.node_id)}
            <a href="/patches/{m.node_slug}" class="patch-item" onclick={(e) => { e.preventDefault(); navigate(`/patches/${m.node_slug}`); }}>
              <span class="patch-item-name">{m.node_name}</span>
              <span class="patch-item-marks">
                {#if m.title}<span class="lt-pill patch-item-title" title="A title this patch gave. It is a label and carries no powers.">{m.title}</span>{/if}
                <span class="lt-pill lt-tone-primary">admin</span>
              </span>
            </a>
          {/each}
        </div>
      </section>
    {/if}

    {#if memberOf.length > 0}
      <section class="profile-section">
        <h3 class="section-title">Member of</h3>
        <div class="patch-list">
          {#each memberOf as m (m.node_id)}
            <a href="/patches/{m.node_slug}" class="patch-item" onclick={(e) => { e.preventDefault(); navigate(`/patches/${m.node_slug}`); }}>
              <span class="patch-item-name">{m.node_name}</span>
              <span class="patch-item-marks">
                {#if m.title}<span class="lt-pill patch-item-title" title="A title this patch gave. It is a label and carries no powers.">{m.title}</span>{/if}
                <span class="lt-pill">member</span>
              </span>
            </a>
          {/each}
        </div>
      </section>
    {/if}

    {#if addedPatches.length > 0}
      <section class="profile-section">
        <h3 class="section-title">Brought to the quilt</h3>
        <div class="patch-list">
          {#each addedShown as p (p.slug)}
            <a href="/patches/{p.slug}" class="patch-item" onclick={(e) => { e.preventDefault(); navigate(`/patches/${p.slug}`); }}>
              <span class="patch-item-name">{p.name}</span>
            </a>
          {/each}
        </div>
        {#if addedPatches.length > ADDED_FOLD}
          <button type="button" class="lt-btn lt-btn-link lt-btn-sm" onclick={() => { showAllAdded = !showAllAdded; }}>
            {showAllAdded ? 'Show fewer' : 'Show all'}
          </button>
        {/if}
      </section>
    {/if}

    {#if !suspended && adminOf.length === 0 && memberOf.length === 0 && !profile.bio && profileLinks.length === 0 && addedPatches.length === 0}
      <div class="profile-empty">
        <p class="lt-muted">Nothing here yet.</p>
        {#if isSelf}
          <p class="lt-muted">Memberships you've hidden don't appear on your profile. Manage them in <a href="/settings/patches" onclick={(e) => { e.preventDefault(); navigate('/settings/patches'); }}>Settings</a>.</p>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .profile {
    max-width: var(--pw-measure-narrow);
    margin: 0 auto;
    /* Padding comes from SocialShell's .social-main container (issue #17). */
  }

  .profile-loading {
    padding: 3rem 0;
    text-align: center;
  }

  .skel {
    background: var(--color-overlay);
    border-radius: 4px;
  }

  .skel-avatar {
    width: 72px;
    height: 72px;
    border-radius: 50%;
    margin: 0 auto;
  }

  .profile-error {
    text-align: center;
    padding: 3rem 0;
  }

  .profile-error h2 {
    margin-bottom: 0.5rem;
  }

  /* Header */
  .profile-header {
    text-align: center;
    margin-bottom: 1.5rem;
  }

  .profile-avatar {
    --lt-avatar-size: 72px;
    background: var(--color-overlay);
    color: var(--color-text);
    font-weight: 700;
    display: grid;
    margin: 0 auto 0.75rem;
  }

  .profile-name {
    font-size: 1.75rem;
    font-weight: 700;
    margin-bottom: 0.25rem;
  }

  .profile-username {
    font-size: 0.85rem;
    margin-bottom: 0.75rem;
  }

  .profile-bio {
    font-size: 0.9rem;
    color: var(--color-text-muted);
    line-height: 1.6;
    max-width: 440px;
    margin: 0 auto;
  }

  .btn-edit {
    margin-top: 1rem;
  }

  .profile-report {
    margin-top: 0.75rem;
    display: flex;
    align-items: center;
    justify-content: center;
    flex-wrap: wrap;
    gap: 0.25rem 0.5rem;
  }

  .blocked-note {
    font-size: 0.85rem;
  }

  .suspended-note {
    margin: 0 0 1rem;
  }

  /* Sections */
  .profile-section {
    border-top: 1px solid var(--color-border);
    padding: 1.25rem 0;
  }

  .section-title {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--color-text-muted);
    margin-bottom: 0.75rem;
    text-align: center;
  }

  .link-list {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
  }

  .about-link {
    display: block;
    font-size: 0.88rem;
    color: var(--color-primary);
    text-decoration: none;
    padding: 0.2rem 0;
    text-align: center;
  }

  .about-link:hover {
    text-decoration: underline;
  }

  /* Patch memberships */
  .patch-list {
    display: flex;
    flex-direction: column;
  }

  .patch-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    padding: 0.5rem;
    text-decoration: none;
    color: var(--color-text);
    border-radius: var(--radius);
    transition: background 100ms ease;
  }

  .patch-item:hover {
    background: var(--color-overlay);
    text-decoration: none;
  }

  .patch-item-name {
    font-size: 0.88rem;
    font-weight: 500;
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .profile-empty {
    text-align: center;
    padding: 2rem 0;
    border-top: 1px solid var(--color-border);
  }

  /* Shared contact items are drawn by ContactItems (docs/adr/083); only the
     copy above them belongs to this page. */
  .contact-why {
    margin: -0.25rem 0 0.6rem;
    font-size: 0.85rem;
  }

  .patch-item-title {
    font-style: italic;
  }
  .patch-item-marks {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
</style>
