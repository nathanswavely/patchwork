<script>
  import { api } from '../lib/api.js';
  import { allMyMemberships } from '../lib/pages.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import { getUser } from '../stores/auth.svelte.js';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import JoinSheet from '../components/JoinSheet.svelte';
  import { formatDay as formatDate } from '../lib/datetime.js';
  import { CONTACT_KIND_WORD } from '../lib/contactItems.js';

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

  // The contact card (docs/adr/083). This page is where sharing happens,
  // because granting is patch-first: you decide to be reachable standing in
  // a room with people, not while editing a form. The items themselves are
  // owned by Profile settings; here you only choose which of them a patch
  // may read.
  let user = $derived(getUser());
  let myItems = $state([]);
  let cardEmpty = $derived(myItems.length === 0);
  // The patch whose picker is open, and the tentative set inside it. Held
  // apart from the row so cancelling changes nothing.
  let sharingFor = $state(null);
  let sharingIds = $state([]);
  let sharingBusy = $state(false);

  $effect(() => {
    api('users/me/contact-items')
      .then((data) => { myItems = data.items || []; })
      .catch(() => { myItems = []; });
  });

  async function openSharing(m) {
    sharingFor = m.node_slug;
    sharingIds = [];
    try {
      const data = await api(`nodes/${m.node_slug}/contact-shares`);
      sharingIds = (data.items || []).filter((it) => it.shared).map((it) => it.id);
    } catch (e) {
      showToast(e.message || 'Failed to load contact sharing', 'error');
      sharingFor = null;
    }
  }

  function toggleSharingId(id) {
    sharingIds = sharingIds.includes(id)
      ? sharingIds.filter((x) => x !== id)
      : [...sharingIds, id];
  }

  // The whole set, replaced: a partial update of a disclosure set is a
  // request to get it half-applied.
  async function saveSharing(m) {
    sharingBusy = true;
    try {
      await api(`nodes/${m.node_slug}/contact-shares`, {
        method: 'PUT',
        body: { item_ids: sharingIds },
      });
      m.contact_items_shared = sharingIds.length;
      sharingFor = null;
      showToast(
        sharingIds.length === 0
          ? `${m.node_name || m.node_slug} can no longer reach you`
          : `${m.node_name || m.node_slug} can reach you by ${sharingIds.length === 1 ? '1 item' : `${sharingIds.length} items`}`,
        'info',
      );
    } catch (e) {
      showToast(e.message || 'Failed to update contact sharing', 'error');
    } finally {
      sharingBusy = false;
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

  // One switch, both directions: hiding a membership removes it from your
  // profile AND from the patch's public member list. The patch's admins and
  // members still see you (docs/adr/006).
  async function toggleVisibility(m) {
    try {
      await api(`users/me/memberships/${m.node_id}`, {
        method: 'PATCH',
        body: { visible: !m.visible },
      });
      m.visible = !m.visible;
      showToast(m.visible ? 'Membership visible to the public' : 'Membership hidden from the public', 'info');
    } catch (e) {
      showToast(e.message || 'Failed to update visibility', 'error');
    }
  }


  // The name you go by in one patch
  // (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
  // Presentation only: it still links to your profile, and the editor says so
  // in its own words so nobody takes it for a second identity.
  // A title is given by a patch's admins and is the holder's to remove
  // (GitHub issue 551). Nothing here can set one.
  async function removeTitle(m) {
    try {
      await api(`users/me/memberships/${m.node_id}`, { method: 'PATCH', body: { title: '' } });
      m.title = '';
      // Removing sticks: the patch's admins cannot give another until this
      // person allows it, here, where they removed it.
      m.title_declined = true;
      showToast("Title removed. This patch's admins can't give you another unless you allow it.", 'info');
    } catch (e) {
      showToast(e.message || 'Failed to remove the title', 'error');
    }
  }

  async function allowTitle(m) {
    try {
      await api(`users/me/memberships/${m.node_id}`, { method: 'PATCH', body: { allow_title: true } });
      m.title_declined = false;
      showToast("This patch's admins can give you a title again", 'info');
    } catch (e) {
      showToast(e.message || 'Failed to allow a title', 'error');
    }
  }

  let namingFor = $state(null);
  let namingValue = $state('');
  let namingBusy = $state(false);

  function openNaming(m) {
    namingFor = m.node_slug;
    namingValue = m.patch_name || '';
  }

  async function saveNaming(m, value) {
    namingBusy = true;
    try {
      const data = await api(`users/me/memberships/${m.node_id}`, {
        method: 'PATCH',
        body: { patch_name: value },
      });
      m.patch_name = data.patch_name || '';
      namingFor = null;
      showToast(
        m.patch_name
          ? `You go by ${m.patch_name} in ${m.node_name || m.node_slug}`
          : `You go by your account's name in ${m.node_name || m.node_slug}`,
        'info',
      );
    } catch (e) {
      showToast(e.message || 'Failed to save the name', 'error');
    } finally {
      namingBusy = false;
    }
  }
</script>

{#snippet titleMark(m)}
  {#if m.title}
    <span class="lt-pill own-title" title="A title this patch's admins gave you. It is a label and carries no powers.">{m.title}</span>
    <ConfirmAction label="Remove title" confirmLabel="Remove title" variant="default" onConfirm={() => removeTitle(m)} />
  {:else if m.title_declined}
    <span class="lt-muted own-title" title="You removed the title this patch's admins gave you, so they can't give you another.">no title</span>
    <button class="lt-btn lt-btn-sm" onclick={() => allowTitle(m)}>Allow a title</button>
  {/if}
{/snippet}

{#snippet nameToggle(m)}
  <button
    class="lt-btn lt-btn-sm vis-toggle"
    title="The name you are shown by inside this patch. Everywhere else you keep your account's name."
    aria-expanded={namingFor === m.node_slug}
    onclick={() => (namingFor === m.node_slug ? (namingFor = null) : openNaming(m))}
  >
    {#if m.patch_name}
      Name here: {m.patch_name}
    {:else}
      Name here: same as account
    {/if}
  </button>
{/snippet}

{#snippet nameEditor(m)}
  {#if namingFor === m.node_slug}
    <form class="contact-picker" onsubmit={(e) => { e.preventDefault(); saveNaming(m, namingValue); }}>
      <label class="lt-label" for="patch-name-{m.node_id}">Your name in {m.node_name || m.node_slug}</label>
      <input
        class="lt-field name-here-input"
        data-density="compact"
        id="patch-name-{m.node_id}"
        type="text"
        maxlength="50"
        placeholder={user?.display_name || user?.username || ''}
        bind:value={namingValue}
        disabled={namingBusy}
      />
      <p class="lt-muted contact-picker-hint">
        This patch shows you by this name: in its member list, on its
        noticeboard and in its proposals and votes. It does not hide your
        account. The name still links to your profile, and @{user?.username}
        is shown beside it. Every other patch keeps your account's name.
      </p>
      <div class="contact-picker-actions">
        <button class="lt-btn lt-btn-primary lt-btn-sm" type="submit" disabled={namingBusy}>Save</button>
        {#if m.patch_name}
          <button class="lt-btn lt-btn-sm" type="button" disabled={namingBusy} onclick={() => saveNaming(m, '')}>Use my account's name</button>
        {/if}
        <button class="lt-btn lt-btn-sm" type="button" disabled={namingBusy} onclick={() => (namingFor = null)}>Cancel</button>
      </div>
    </form>
  {/if}
{/snippet}

{#snippet contactToggle(m)}
  <button
    class="lt-btn lt-btn-sm vis-toggle"
    class:contact-shared={m.contact_items_shared > 0}
    disabled={cardEmpty}
    title={cardEmpty
      ? 'Add something to your contact card first, under Profile.'
      : 'Choose which of your contact items this patch\'s admins and members can read. Its followers never can.'}
    onclick={() => (sharingFor === m.node_slug ? (sharingFor = null) : openSharing(m))}
  >
    {#if m.contact_items_shared > 0}
      Contact: {m.contact_items_shared} shared
    {:else}
      Contact: not shared
    {/if}
  </button>
{/snippet}

{#snippet contactPicker(m)}
  {#if sharingFor === m.node_slug}
    <div class="contact-picker">
      <p class="lt-muted contact-picker-hint">
        What {m.node_name || m.node_slug} can reach you by. Its admins and
        members see whatever you tick here, including anyone who joins later.
      </p>
      <ul class="contact-picker-list">
        {#each myItems as it (it.id)}
          <li>
            <label>
              <input
                type="checkbox"
                checked={sharingIds.includes(it.id)}
                disabled={sharingBusy}
                onchange={() => toggleSharingId(it.id)}
              />
              <span class="contact-picker-kind">{CONTACT_KIND_WORD[it.kind] || it.kind}</span>
              <span class="contact-picker-value">{it.value}</span>
              {#if it.label}<span class="lt-muted">{' · '}{it.label}</span>{/if}
            </label>
          </li>
        {/each}
      </ul>
      <div class="contact-picker-actions">
        <button class="lt-btn lt-btn-primary lt-btn-sm" disabled={sharingBusy} onclick={() => saveSharing(m)}>Save</button>
        <button class="lt-btn lt-btn-sm" disabled={sharingBusy} onclick={() => (sharingFor = null)}>Cancel</button>
      </div>
    </div>
  {/if}
{/snippet}

{#snippet visibilityToggle(m)}
  <button
    class="lt-btn lt-btn-sm vis-toggle"
    class:vis-hidden={!m.visible}
    title={m.visible
      ? 'Shown on your profile and the patch\'s public member list. Click to hide from both.'
      : 'Hidden from your profile and the patch\'s public member list. Its admins and members still see you. Click to show.'}
    onclick={() => toggleVisibility(m)}
  >
    {m.visible ? 'Public' : 'Hidden'}
  </button>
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
        then give them to patches one at a time here.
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
                {@render visibilityToggle(m)}
                {@render nameToggle(m)}
                {@render contactToggle(m)}
              </div>
            </div>
            {@render nameEditor(m)}
            {@render contactPicker(m)}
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
                {@render visibilityToggle(m)}
                {@render nameToggle(m)}
                {@render contactToggle(m)}
                <ConfirmAction label="Leave" variant="warning" onConfirm={() => handleLeave(m)} />
              </div>
            </div>
            {@render nameEditor(m)}
            {@render contactPicker(m)}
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
              <ConfirmAction label="Unfollow" variant="default" onConfirm={() => handleLeave(m)} />
            </div>
          </div>
        {/each}
      </section>
    {/if}
    {/if}
  {/if}
</div>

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

  .vis-toggle {
    border: 1px solid var(--color-border);
    background: var(--color-surface);
    color: var(--color-text-muted);
    border-radius: 999px;
  }

  .vis-toggle.vis-hidden {
    color: var(--color-warning, #b45309);
    border-color: currentColor;
  }

  .vis-toggle.contact-shared {
    color: var(--color-primary);
    border-color: currentColor;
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

  /* One patch and, when open, the picker for what it can reach you by
     (docs/adr/083). The picker sits under its row rather than in a dialog:
     the decision is about this patch, so it stays attached to it. */
  .patch-entry + .patch-entry {
    border-top: 1px solid var(--color-border);
  }
  .contact-picker {
    padding: 0 0 0.75rem 0;
  }
  .contact-picker-hint {
    margin: 0 0 0.5rem;
    font-size: 0.85rem;
  }
  .contact-picker-list {
    list-style: none;
    margin: 0 0 0.6rem;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .contact-picker-list label {
    display: flex;
    align-items: baseline;
    gap: 0.45rem;
    font-size: 0.9rem;
    cursor: pointer;
  }
  .contact-picker-kind {
    font-weight: 600;
    min-width: 4.5rem;
  }
  .contact-picker-value {
    word-break: break-word;
  }
  .contact-picker-actions {
    display: flex;
    gap: 0.4rem;
  }

  /* A phone, where the controls are always on the line under the name:
     the joined date is the first thing to give up its room, and the one
     act that ends the relationship (Leave, or its confirm) sits apart
     from the two that tune it. */
  @media (max-width: 640px) {
    .joined-date {
      display: none;
    }

    .patch-actions {
      flex-grow: 1;
    }

    .patch-actions > :global(.lt-btn-warning),
    .patch-actions > :global(.lt-confirm) {
      margin-left: auto;
    }
  }

  .name-here-input {
    width: 100%;
    max-width: 22rem;
  }

  .own-title {
    font-style: italic;
  }
</style>
