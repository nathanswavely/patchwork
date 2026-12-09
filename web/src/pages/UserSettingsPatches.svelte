<script>
  import { api } from '../lib/api.js';
  import { allMyMemberships } from '../lib/pages.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import JoinSheet from '../components/JoinSheet.svelte';
  import YouInPatchSheet from '../components/YouInPatchSheet.svelte';
  import { formatDay as formatDate } from '../lib/datetime.js';

  let patches = $state([]);
  let loading = $state(true);
  let error = $state('');

  // Claims the caller holds (docs/adr/039). Deliberately not part of
  // me/nodes: an approved claimant holds no membership until setup activates
  // the patch, so a claim is not a relationship to a patch — it is an act
  // still owed on one. Until this section existed, the only trace of an
  // approved claim was the notification that announced it, and the 14-day
  // setup window could close without the claimant seeing a thing.
  let myClaims = $state([]);

  $effect(() => {
    loadPatches();
    loadClaims();
    loadArchived();
  });

  // Patches this person administers that nobody can open (docs/adr/034).
  //
  // Archiving is reversible and instance-admin-only to undo, so a patch
  // archived by accident simply vanishes: every slug route refuses it, no
  // list names it, and the membership that makes you responsible for it is
  // filtered out of this page's own query. A printmaker archived a
  // duplicate of her press, and learned a year later — from her personal
  // export, not from the product — that it was still there and still
  // carrying an election. Asked for by name, so no other client's idea of
  // "my patches" gains a row it cannot open.
  let archivedPatches = $state([]);

  async function loadArchived() {
    try {
      archivedPatches = await allMyMemberships({ status: 'archived' });
    } catch {
      archivedPatches = [];
    }
  }

  async function loadClaims() {
    try {
      const data = await api('users/me/claims');
      myClaims = data.items || [];
    } catch {
      myClaims = [];
    }
  }

  async function loadPatches() {
    loading = true;
    error = '';
    try {
      patches = await allMyMemberships();
    } catch (e) {
      error = e.message || 'Failed to load patches';
      patches = [];
    } finally {
      loading = false;
    }
  }

  // me/nodes serves 'active' and 'pending', and a pending request is not a
  // membership: sorting by role alone filed a request you had not been
  // answered on under "Member of" and badged it 'member'.
  let adminPatches = $derived(patches.filter(m => m.role === 'admin' && m.status === 'active'));
  let memberPatches = $derived(patches.filter(m => m.role === 'member' && m.status === 'active'));
  // `requested`, not status: a follower who has asked keeps an active
  // follower row and carries the request beside it, so they are listed
  // under Requested and under Following at once
  // (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
  let pendingPatches = $derived(patches.filter(m => m.requested));
  let followerPatches = $derived(patches.filter(m => m.role === 'follower' && m.status === 'active'));

  /**
   * The member rung renders only where it can succeed (docs/adr/042), the
   * same rule the relationship row runs: an unclaimed patch takes followers
   * only and invite_only refuses the request outright (memberships.go), so
   * this list wore a blue button that answered every click with a 403. The
   * reason is worn as state on the row instead — a door that cannot open is
   * worse than no door, and its error message is addressed to a reader who
   * should never have been offered the click.
   */
  function rungFor(m) {
    if (m.node_status === 'unclaimed' || m.membership_policy === 'invite_only') return null;
    return m.membership_policy === 'approval_required' ? 'Send request' : 'Become a member';
  }

  const STATE_NOTE = {
    unclaimed: {
      label: 'unclaimed',
      title: 'No one runs this patch yet. User can follow, but not join.',
    },
    invite_only: {
      label: 'invite only',
      title: 'This patch adds members by invitation. An admin has to invite you.',
    },
  };

  function stateNote(m) {
    if (m.node_status === 'unclaimed') return STATE_NOTE.unclaimed;
    if (m.membership_policy === 'invite_only') return STATE_NOTE.invite_only;
    return null;
  }

  // Two verbs, two routes (docs/adr/088). Leaving exits a relationship;
  // withdrawing retracts a request that was never answered. The button says
  // which, rather than the row: a follower who has asked holds both, one
  // under Following and one under Requested, and each button ends only the
  // thing it names. Separate routes are also what make a stale page safe: if
  // the request was approved between load and click, /withdraw refuses
  // rather than quietly resigning a membership this person did not know
  // they had.
  async function handleLeave(m, withdrawing = false) {
    try {
      await api(`nodes/${m.node_slug}/${withdrawing ? 'withdraw' : 'leave'}`, { method: 'POST' });
      await loadMemberships();
      await loadPatches();
      // One wording per event, matching the relationship row: unfollowing
      // is not leaving, and withdrawing a request is neither.
      const said = withdrawing
        ? 'Request withdrawn'
        : m.role === 'follower' ? 'Unfollowed patch' : 'Left patch';
      showToast(said, 'info');
    } catch (e) {
      showToast(e.message || (withdrawing ? 'Failed to withdraw request' : 'Failed to leave'), 'error');
    }
  }

  // The join ceremony is the join sheet (docs/adr/040), here as on the patch
  // page — an approval-required patch gets its intro message either way,
  // rather than a silent request from whichever surface you happened to
  // start from.
  let joinTarget = $state(null);
  let joining = $state(false);

  async function handleJoin(message, listed = true) {
    const target = joinTarget;
    if (!target) return;
    joining = true;
    try {
      const result = await api(`nodes/${target.node_slug}/join`, {
        method: 'POST',
        body: message ? { message, visible: listed } : { visible: listed },
      });
      await loadMemberships();
      await loadPatches();
      showToast(result.status === 'pending' ? 'Membership request sent' : 'You are now a member', 'success');
    } catch (e) {
      showToast(e.message || 'Could not join', 'error');
    } finally {
      joining = false;
      joinTarget = null;
    }
  }

  // What a person controls about themselves in one patch lives in one
  // sheet (GitHub issue 567), the same one the patch's own standing menu
  // opens. This page lists the patches and says in a line what is set on
  // each; it used to carry a pill per setting, each a label and a button at
  // once, with its editor unfolding in the middle of the list.
  let manageTarget = $state(null);

  // The contact card (docs/adr/083) is owned by Profile settings. Sharing
  // it is patch-first and happens in the sheet; this page only needs to
  // know whether there is anything to share, for the hint above the list.
  let cardEmpty = $state(false);
  $effect(() => {
    api('users/me/contact-items')
      .then((data) => { cardEmpty = (data.items || []).length === 0; })
      .catch(() => { cardEmpty = false; });
  });

  // Patches this person has quieted (issue #557). The endpoint names only
  // those, so a patch absent from the map hears everything.
  let levels = $state({});
  $effect(() => {
    api('users/me/patch-notification-levels')
      .then((data) => {
        const map = {};
        for (const it of data.items || []) map[it.node_slug] = it.level;
        levels = map;
      })
      .catch(() => { levels = {}; });
  });

  function noteLevel(m, level) {
    levels = { ...levels, [m.node_slug]: level };
  }

  // One line saying what is set on a patch, so the list can be read without
  // opening anything. Only what differs from how a membership is born.
  function summaryOf(m) {
    const parts = [];
    if (m.role !== 'follower') {
      if (m.patch_name) parts.push(`Goes by ${m.patch_name}`);
      if (!m.visible) parts.push('Not listed publicly');
      if (m.contact_items_shared > 0) {
        parts.push(m.contact_items_shared === 1 ? '1 contact item shared' : `${m.contact_items_shared} contact items shared`);
      }
    }
    const level = levels[m.node_slug];
    if (level === 'important') parts.push('Important notifications only');
    if (level === 'nothing') parts.push('Notifications off');
    return parts.join(' · ');
  }
</script>

{#snippet titleMark(m)}
  {#if m.title}
    <span class="lt-pill own-title" title="A title from this patch's admins. A label only, no powers.">{m.title}</span>
  {/if}
{/snippet}

{#snippet summaryLine(m)}
  {@const said = summaryOf(m)}
  {#if said}
    <p class="lt-muted patch-summary">{said}</p>
  {/if}
{/snippet}

{#snippet manageButton(m)}
  <button class="lt-btn lt-btn-sm" onclick={() => { manageTarget = m; }}>Manage</button>
{/snippet}

<div class="settings-patches">
  {#if loading}
    <p class="lt-muted">Loading...</p>
  {:else if error}
    <p class="lt-error-text">{error}</p>
  {:else}
    {#if myClaims.length > 0}
      <section class="patch-section">
        <h3 class="section-heading">Claiming</h3>
        {#each myClaims as c (c.id)}
          <div class="lt-item patch-row">
            <div class="lt-item-main patch-info">
              <a href="/patches/{c.node_slug}" class="patch-name" onclick={(e) => { e.preventDefault(); navigate(`/patches/${c.node_slug}`); }}>
                {c.node_name || c.node_slug}
              </a>
              {#if c.status === 'approved'}
                <!-- The thing this section exists to say. Not a badge on the
                     patch itself: docs/adr/039 keeps the patch reading
                     unclaimed to every visitor, and this is the claimant
                     reading their own claim. -->
                <span
                  class="lt-pill lt-tone-primary"
                  title="Your claim cleared. Setup is where the patch becomes active and you become its admin. Until you submit it, the patch still reads as unclaimed to everyone else."
                >ready to set up</span>
              {:else}
                <span class="lt-pill state-badge" title="Nobody has answered this claim yet.">claim under review</span>
              {/if}
              <span class="lt-muted joined-date">
                {#if c.status === 'approved' && c.setup_expires_at}
                  expires {formatDate(c.setup_expires_at)}
                {:else}
                  claimed {formatDate(c.created_at)}
                {/if}
              </span>
            </div>
            <div class="lt-item-actions patch-actions">
              {#if c.status === 'approved'}
                <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => navigate(`/patches/${c.node_slug}/setup`)}>Set up patch</button>
              {:else}
                <button class="lt-btn lt-btn-sm" onclick={() => navigate(`/patches/${c.node_slug}/claim`)}>View claim</button>
              {/if}
            </div>
          </div>
        {/each}
      </section>
    {/if}

    {#if archivedPatches.length > 0}
      <section class="patch-section">
        <h3 class="section-heading">Archived</h3>
        <p class="lt-muted section-note">
          You run these and nobody can open them. Restoring a patch is an
          instance admin's to do.
        </p>
        {#each archivedPatches as m (m.node_slug)}
          <div class="lt-item patch-row">
            <div class="lt-item-main patch-info">
              <!-- No link. Every slug route refuses an archived patch, so
                   one here would be a door onto the refusal this section
                   exists to explain. -->
              <span class="patch-name plain">{m.node_name || m.node_slug}</span>
              <span class="lt-pill state-badge" title="Archived patches are hidden from everyone, including you.">archived</span>
              <!-- The address, because the patch that lands here is very
                   often a duplicate of one still running and the name is
                   then the same on both rows. It is the only thing that
                   tells them apart. -->
              <span class="lt-muted joined-date">/{m.node_slug}</span>
              <span class="lt-muted joined-date">joined {formatDate(m.joined_at)}</span>
            </div>
          </div>
        {/each}
      </section>
    {/if}

    {#if patches.length === 0 && myClaims.length === 0 && archivedPatches.length === 0}
    <p class="lt-muted">You haven't joined any patches yet.</p>
    {:else if patches.length > 0}
    {#if cardEmpty && (adminPatches.length > 0 || memberPatches.length > 0)}
      <p class="lt-muted contact-hint">
        Your contact card is empty. Add the ways you are willing to be reached
        under
        <a href="/settings" onclick={(e) => { e.preventDefault(); navigate('/settings'); }}>Profile</a>,
        then give them to patches one at a time with Manage.
      </p>
    {/if}
    {#if adminPatches.length > 0}
      <section class="patch-section">
        <h3 class="section-heading">Managing</h3>
        {#each adminPatches as m (m.node_slug)}
          <div class="patch-entry">
            <div class="lt-item patch-row">
              <div class="lt-item-main patch-info">
                <a href="/patches/{m.node_slug}" class="patch-name" onclick={(e) => { e.preventDefault(); navigate(`/patches/${m.node_slug}`); }}>
                  {m.node_name || m.node_slug}
                </a>
                <span class="lt-pill">admin</span>
                {@render titleMark(m)}
                <span class="lt-muted joined-date">{formatDate(m.joined_at)}</span>
              </div>
              <div class="lt-item-actions patch-actions">
                {@render manageButton(m)}
              </div>
            </div>
            {@render summaryLine(m)}
          </div>
        {/each}
      </section>
    {/if}

    {#if memberPatches.length > 0}
      <section class="patch-section">
        <h3 class="section-heading">Member of</h3>
        {#each memberPatches as m (m.node_slug)}
          <div class="patch-entry">
            <div class="lt-item patch-row">
              <div class="lt-item-main patch-info">
                <a href="/patches/{m.node_slug}" class="patch-name" onclick={(e) => { e.preventDefault(); navigate(`/patches/${m.node_slug}`); }}>
                  {m.node_name || m.node_slug}
                </a>
                <span class="lt-pill">member</span>
                {@render titleMark(m)}
                <span class="lt-muted joined-date">{formatDate(m.joined_at)}</span>
              </div>
              <div class="lt-item-actions patch-actions">
                {@render manageButton(m)}
              </div>
            </div>
            {@render summaryLine(m)}
          </div>
        {/each}
      </section>
    {/if}

    {#if pendingPatches.length > 0}
      <section class="patch-section">
        <h3 class="section-heading">Requested</h3>
        {#each pendingPatches as m (m.node_slug)}
          <div class="lt-item patch-row">
            <div class="lt-item-main patch-info">
              <a href="/patches/{m.node_slug}" class="patch-name" onclick={(e) => { e.preventDefault(); navigate(`/patches/${m.node_slug}`); }}>
                {m.node_name || m.node_slug}
              </a>
              <span class="lt-pill" title="This patch's admins have not answered your request yet.">awaiting approval</span>
              <span class="lt-muted joined-date">asked {formatDate(m.requested_at || m.joined_at)}</span>
            </div>
            <!-- No contact control: a pending request is not standing in the
                 room yet, so there is nothing to share into (docs/adr/083). -->
            <div class="lt-item-actions patch-actions">
              <ConfirmAction label="Withdraw" variant="default" onConfirm={() => handleLeave(m, true)} />
            </div>
          </div>
        {/each}
      </section>
    {/if}

    {#if followerPatches.length > 0}
      <section class="patch-section">
        <h3 class="section-heading">Following</h3>
        {#each followerPatches as m (m.node_slug)}
          {@const rung = rungFor(m)}
          {@const note = stateNote(m)}
          <div class="patch-entry">
          <div class="lt-item patch-row">
            <div class="lt-item-main patch-info">
              <a href="/patches/{m.node_slug}" class="patch-name" onclick={(e) => { e.preventDefault(); navigate(`/patches/${m.node_slug}`); }}>
                {m.node_name || m.node_slug}
              </a>
              <span class="lt-pill">following</span>
              {#if note}
                <span class="lt-pill state-badge" title={note.title}>{note.label}</span>
              {/if}
              <span class="lt-muted joined-date">{formatDate(m.joined_at)}</span>
            </div>
            <div class="lt-item-actions patch-actions">
              <!-- Not while a request is open: it is listed under Requested,
                   and the server refuses a second one. -->
              {#if rung && !m.requested}
                <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => { joinTarget = m; }} disabled={joining}>{rung}</button>
              {/if}
              {@render manageButton(m)}
            </div>
          </div>
          {@render summaryLine(m)}
          </div>
        {/each}
      </section>
    {/if}
    {/if}
  {/if}
</div>

<YouInPatchSheet
  open={!!manageTarget}
  onClose={() => { manageTarget = null; }}
  membership={manageTarget}
  onLeave={(m) => handleLeave(m)}
  onLevelChange={noteLevel}
/>

<JoinSheet
  open={!!joinTarget}
  onClose={() => { joinTarget = null; }}
  onConfirm={handleJoin}
  slug={joinTarget?.node_slug || ''}
  patchName={joinTarget?.node_name || joinTarget?.node_slug || ''}
  membershipPolicy={joinTarget?.membership_policy || 'open'}
  submitting={joining}
/>

<style>
  .settings-patches {
    padding: 0;
  }

  .patch-section {
    margin-bottom: 1.5rem;
  }

  .patch-section:last-child {
    margin-bottom: 0;
  }

  .section-heading {
    font-size: 0.75rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--color-text-muted);
    font-weight: 600;
    margin-bottom: 0.5rem;
  }

  /* A row is Liquid Textile's .lt-item: the name keeps 14rem and the
     controls wrap under it when they cannot sit beside it. Side by side
     they never shrank, so the name went to nothing and a Leave button
     acted on a row nobody could identify. */
  .patch-info {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    /* The badges and dates beside the name never wrap, so on a phone they
       took the whole line and squeezed the name itself to nothing: every
       row on this page read as a row of chips belonging to no patch.
       Wrapping keeps the name on the first line and drops the rest under
       it. Found on a 375px viewport, where the archived section below is
       three chips wide and could not be read at all. */
    flex-wrap: wrap;
  }

  .patch-name {
    font-size: 0.9rem;
    font-weight: 500;
    color: var(--color-text);
    text-decoration: none;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .patch-name:hover {
    color: var(--color-primary);
  }

  /* An archived patch's name is not a link, so it must not light up like
     one under the cursor. */
  .patch-name.plain:hover {
    color: var(--color-text);
  }

  .section-note {
    font-size: 0.8rem;
    line-height: 1.5;
    margin: -0.25rem 0 0.6rem;
  }

  .joined-date {
    font-size: 0.75rem;
    flex-shrink: 0;
  }

  /* State is not a role: the reason a rung is absent is worn quietly next
     to the badge that says where you stand, never dressed as one. */
  .state-badge {
    background: transparent;
    border: 1px dashed var(--color-border);
    color: var(--color-text-muted);
    font-weight: 500;
  }

  /* An act still owed, not a state being endured: this one is the only
     badge on the page that asks for something, so it is the only one that
     carries the page's own colour. */

  .contact-hint {
    font-size: 0.85rem;
    margin-bottom: 1rem;
  }

  /* One patch: its row, and under it the line saying what is set there. */
  .patch-entry + .patch-entry {
    border-top: 1px solid var(--color-border);
  }

  .patch-summary {
    font-size: 0.8rem;
    margin: -0.15rem 0 0.6rem;
  }

  /* A phone, where the controls are always on the line under the name:
     the joined date is the first thing to give up its room, and the last
     control (Manage, or Withdraw and its confirm on a request) sits at
     the row's far edge, apart from anything before it. */
  @media (max-width: 640px) {
    .joined-date {
      display: none;
    }

    .patch-actions {
      flex-grow: 1;
    }

    .patch-actions > :global(.lt-btn:last-child),
    .patch-actions > :global(.lt-confirm) {
      margin-left: auto;
    }
  }

  .own-title {
    font-style: italic;
  }
</style>
