<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { formatDay } from '../lib/datetime.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { getUser } from '../stores/auth.svelte.js';
  import { navigate } from '../stores/router.svelte.js';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import Skeleton from '../components/Skeleton.svelte';
  import PatchMembersVisibility from '../components/PatchMembersVisibility.svelte';
  import PatchMembersPending from '../components/PatchMembersPending.svelte';
  import PatchMembersInvites from '../components/PatchMembersInvites.svelte';
  import PatchMembersBanned from '../components/PatchMembersBanned.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  // Where the council is elected, this dropdown does not make an admin
  // (docs/adr/100). Two founders used it believing they were doing the
  // ordinary thing and ended up with three admins, no new seats and no
  // election, on a patch whose governance page says the community elects
  // its council. The Admin option is withdrawn here and the section says
  // what fills a seat instead.
  let council = $state(null);
  let electedCouncil = $derived(
    council?.rules?.leadership_model === 'elected' && council?.rules?.leadership_venue !== 'elsewhere'
  );
  let councilSeats = $derived(council?.seats || []);
  let vacantSeats = $derived(councilSeats.filter((seat) => seat.vacant).length);
  let nextContestOpens = $derived(council?.next_contest_opens || '');

  // Who removes a member follows how the patch decides
  // (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
  // Where the members vote on proposals, a removal is one more proposal, and
  // this page sends the admin to it. Where the admin decides, or decisions
  // are made at meetings, the admin removes or bans here. A follower is only
  // ever banned, by an admin, on every template.
  let removalByVote = $derived(
    !!council?.rules &&
      council.rules.decision_method !== 'admin' &&
      council.rules.proposal_venue !== 'elsewhere'
  );
  let openPatch = $derived(node?.membership_policy === 'open');
  let myId = $derived(getUser()?.id);

  $effect(() => {
    if (slug) loadCouncil();
  });

  async function loadCouncil() {
    try {
      council = await api(`nodes/${slug}/governance/overview`);
    } catch {
      council = null;
    }
  }

  let members = $state([]);
  let loadingMembers = $state(true);
  let bannedMembers = $state([]);
  let loadingBanned = $state(true);

  // Track pending role changes per user (explicit save)
  let roleEdits = $state({});

  $effect(() => {
    if (slug) {
      loadMembers();
      loadBannedMembers();
      loadTrusted();
    }
  });

  // Invitations (docs/adr/098): the door an invite-only patch never had.
  // An admin asks by username; the person answers. The list rides on the
  // members payload under its own key, for the patch's admins only.
  let invited = $state([]);
  let inviting = $state(false);

  // Trusted contributors
  // (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md):
  // people this patch's admins have let post events without review. They
  // are not members, so they are listed apart, as followers are. The grant
  // is given on the review card where a suggestion is approved; here it is
  // seen and taken back. The read is for the patch's own admins, and anyone
  // else (an instance admin with no role here) is answered with a refusal,
  // which reads as an empty list.
  let trusted = $state([]);
  let removingTrust = $state('');

  async function loadTrusted() {
    try {
      const data = await api(`nodes/${slug}/trusted-contributors`);
      trusted = data.items || [];
    } catch {
      trusted = [];
    }
  }

  // Taking it back tells nobody and leaves what they posted (decisions 5
  // and 9): the events are the patch's, and its admins keep any series.
  async function removeTrust(userId) {
    removingTrust = userId;
    try {
      await api(`nodes/${slug}/trusted-contributors/${userId}`, { method: 'DELETE' });
      showToast('Their events will be reviewed again', 'success');
      await loadTrusted();
    } catch (err) {
      showToast(err.message || 'Could not remove', 'error');
    } finally {
      removingTrust = '';
    }
  }

  // Followers are their own relationship, listed apart and with no role
  // control (docs/adr/117). They used to arrive in the same array as the
  // membership, under a heading that said Active Members, above a count that
  // excluded them — and every row got a role dropdown, so a follower could
  // be handed admin without ever passing through membership. The server
  // refuses that now; this is the same rule where a person can see it.
  let followers = $state([]);

  // Every list on this page is every row, not the first page: the listing
  // is paged, and an admin cannot manage, approve or reinstate somebody the
  // page never loaded. `invited` rides beside the rows, so it is read off
  // the payload as the pages arrive.
  async function loadMembers() {
    loadingMembers = true;
    try {
      let invitedNow = [];
      const [memberRows, followerRows] = await Promise.all([
        allPages(`nodes/${slug}/members`, {}, { onPage: (d) => { invitedNow = d?.invited || invitedNow; } }),
        allPages(`nodes/${slug}/members`, { role: 'follower' }),
      ]);
      members = memberRows;
      invited = invitedNow;
      followers = followerRows;
      roleEdits = {};
    } catch {
      members = [];
      invited = [];
      followers = [];
    } finally {
      loadingMembers = false;
    }
  }

  // A follower is invited, never promoted (docs/adr/117), so their row
  // carries the invitation itself. The invitation sits beside the follow
  // (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md): they keep
  // following, and a decline or a rescind leaves them where they were.
  let invitedIds = $derived(new Set(invited.map((p) => p.user_id)));

  async function inviteFollower(username) {
    if (inviting) return;
    inviting = true;
    try {
      await api(`nodes/${slug}/invitations`, { method: 'POST', body: { username } });
      showToast('Invitation sent', 'success');
      await loadMembers();
    } catch (err) {
      showToast(err.message || 'Could not invite', 'error');
    } finally {
      inviting = false;
    }
  }

  async function loadBannedMembers() {
    loadingBanned = true;
    try {
      bannedMembers = await allPages(`nodes/${slug}/members`, { status: 'banned' });
    } catch {
      bannedMembers = [];
    } finally {
      loadingBanned = false;
    }
  }

  // The row whose ban form is open, and the end date typed into it.
  let banningId = $state('');
  let banUntil = $state('');

  function openBan(userId) {
    banningId = banningId === userId ? '' : userId;
    banUntil = '';
  }

  async function removeMember(userId) {
    try {
      await api(`nodes/${slug}/members/${userId}`, {
        method: 'PATCH',
        body: { status: 'removed' },
      });
      showToast('Removed', 'success');
      await loadMembers();
    } catch (e) {
      showToast(e.message || 'Failed to remove', 'error');
    }
  }

  async function banMember(userId) {
    try {
      await api(`nodes/${slug}/members/${userId}`, {
        method: 'PATCH',
        // The start of the chosen day where the admin is, so "until Jan 15"
        // reads as Jan 15 on this page and the ban lifts as that day begins.
        // A bare date would be midnight UTC, the evening before here.
        body: banUntil
          ? { status: 'banned', banned_until: new Date(`${banUntil}T00:00:00`).toISOString() }
          : { status: 'banned' },
      });
      showToast('Banned', 'success');
      banningId = '';
      await Promise.all([loadMembers(), loadBannedMembers()]);
    } catch (e) {
      showToast(e.message || 'Failed to ban', 'error');
    }
  }

  function proposeRemoval(userId) {
    navigate(`/patches/${slug}/governance/new?type=removal&user=${encodeURIComponent(userId)}`);
  }

  // Tomorrow where the admin is, the earliest end a ban can have.
  function localDay(d) {
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  }
  let minBanDate = $derived(localDay(new Date(Date.now() + 86400000)));

  // Clearing the name a member goes by here, as moderation: an admin resets
  // a name and never gives one
  // (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
  async function resetPatchName(member) {
    try {
      await api(`nodes/${slug}/members/${member.user_id}`, {
        method: 'PATCH',
        body: { patch_name: '' },
      });
      showToast("Name reset. They've been told.", 'success');
      await loadMembers();
    } catch (e) {
      showToast(e.message || 'Failed to reset the name', 'error');
    }
  }

  // A title: a display-only label an admin gives a member (GitHub issue
  // 551). It grants nothing, and the form says so where it is given.
  let titlingId = $state('');
  let titleDraft = $state('');
  let titleBusy = $state(false);

  function openTitle(member) {
    titlingId = member.user_id;
    titleDraft = member.title || '';
  }

  async function saveTitle(member, value) {
    titleBusy = true;
    try {
      await api(`nodes/${slug}/members/${member.user_id}`, {
        method: 'PATCH',
        body: { title: value },
      });
      titlingId = '';
      showToast(value.trim() ? 'Title saved' : 'Title removed', 'success');
      await loadMembers();
    } catch (e) {
      showToast(e.message || 'Failed to save the title', 'error');
    } finally {
      titleBusy = false;
    }
  }

  function setRoleEdit(userId, newRole) {
    roleEdits = { ...roleEdits, [userId]: newRole };
  }

  async function saveRole(userId) {
    const newRole = roleEdits[userId];
    if (!newRole) return;
    try {
      await api(`nodes/${slug}/members/${userId}`, {
        method: 'PATCH',
        body: { role: newRole },
      });
      showToast('Role updated', 'success');
      const { [userId]: _, ...rest } = roleEdits;
      roleEdits = rest;
      await loadMembers();
    } catch (e) {
      showToast(e.message || 'Failed to change role', 'error');
    }
  }
</script>

<div class="settings-members">
  <PatchMembersVisibility />

  <PatchMembersPending {slug} onChanged={loadMembers} />

  <PatchMembersInvites
    {slug}
    patchName={node?.name || ''}
    {invited}
    {loadingMembers}
    onMembersChanged={loadMembers}
  />

  <!-- Active Members -->
  <section class="members-section">
    <h3 class="section-heading">Active Members</h3>

    {#if electedCouncil}
      <p class="council-note lt-muted">
        {#if vacantSeats > 0}
          This patch elects its council, so admins are not made here. {vacantSeats} seat{vacantSeats === 1 ? ' is' : 's are'} vacant: an admin nominates a member on the Governance page and the members ratify it.
        {:else if nextContestOpens}
          This patch elects its council, so admins are not made here. All {councilSeats.length} seat{councilSeats.length === 1 ? '' : 's'} {councilSeats.length === 1 ? 'is' : 'are'} held; the next election opens {formatDay(nextContestOpens)}. To make room sooner, add a seat on the Governance page, or bring a seat's term end forward there.
        {:else}
          This patch elects its council, so admins are not made here. Every seat is held and no election is scheduled. To make room, add a seat on the Governance page.
        {/if}
      </p>
    {/if}

    {#if loadingMembers}
      <Skeleton lines={4} height="0.9rem" />
    {:else if members.length === 0}
      <p class="lt-muted">No members yet.</p>
    {:else}
      <ul class="member-list">
        {#each members as member (member.user_id)}
          <li class="stacked-row">
            <div class="lt-item member-row-main">
              <div class="lt-item-main member-info">
                <span class="member-name">{member.display_name || member.username}</span>
                {#if member.patch_name}
                  <span class="lt-muted member-handle" title="The name this member chose for this patch. Their account is @{member.username}.">@{member.username}</span>
                {/if}
                <span class="lt-pill">{member.role}</span>
                {#if member.title}
                  <span class="lt-pill member-title">{member.title}</span>
                {/if}
              </div>
              <div class="lt-item-actions member-actions">
                <!-- A member who removed their title has refused the next
                     one too, and only they can allow it again, so there is
                     no control to offer here. -->
                {#if member.title_declined}
                  <span class="lt-muted title-declined" title="This member removed their title. Only they can allow another, under My Patches.">Removed their title</span>
                {:else}
                  <button
                    class="lt-btn lt-btn-sm"
                    aria-expanded={titlingId === member.user_id}
                    onclick={() => (titlingId === member.user_id ? (titlingId = '') : openTitle(member))}
                  >
                    {member.title ? 'Change title' : 'Give a title'}
                  </button>
                {/if}
                <select
                  data-density="compact" class="lt-field role-select"
                  value={roleEdits[member.user_id] ?? member.role}
                  onchange={(e) => setRoleEdit(member.user_id, e.target.value)}
                >
                  <!-- Demotion, not a rung to climb: a follower is never
                       promoted from here (docs/adr/117), so this option only
                       ever moves somebody out of the membership. -->
                  <option value="follower">Follower</option>
                  <option value="member">Member</option>
                  <!-- Kept for somebody who already holds the seat, so the
                       control can show their role and demote them. Demotion is
                       untouched; only making an admin moved. -->
                  {#if !electedCouncil || member.role === 'admin'}
                    <option value="admin">Admin</option>
                  {/if}
                </select>
                {#if roleEdits[member.user_id] && roleEdits[member.user_id] !== member.role}
                  <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => saveRole(member.user_id)}>
                    Save
                  </button>
                {/if}
                {#if member.patch_name && member.user_id !== myId}
                  <ConfirmAction
                    label="Reset name"
                    confirmLabel="Reset name"
                    variant="default"
                    onConfirm={() => resetPatchName(member)}
                  />
                {/if}
                {#if member.user_id !== myId}
                  {#if removalByVote}
                    <button class="lt-btn lt-btn-danger lt-btn-sm" onclick={() => proposeRemoval(member.user_id)}>
                      Propose removal
                    </button>
                  {:else}
                    <ConfirmAction
                      label="Remove"
                      confirmLabel="Remove"
                      variant="danger"
                      onConfirm={() => removeMember(member.user_id)}
                    />
                    <button class="lt-btn lt-btn-danger lt-btn-sm" onclick={() => openBan(member.user_id)} aria-expanded={banningId === member.user_id}>
                      Ban
                    </button>
                  {/if}
                {/if}
              </div>
            </div>
            {#if banningId === member.user_id}
              {@render banForm(member)}
            {/if}
            {#if titlingId === member.user_id}
              <form class="title-form" onsubmit={(e) => { e.preventDefault(); saveTitle(member, titleDraft); }}>
                <label class="lt-label" for="title-{member.user_id}">Title</label>
                <input
                  data-density="compact" class="lt-field title-input"
                  id="title-{member.user_id}"
                  type="text"
                  maxlength="40"
                  placeholder="Treasurer"
                  bind:value={titleDraft}
                  disabled={titleBusy}
                />
                <button class="lt-btn lt-btn-primary lt-btn-sm" type="submit" disabled={titleBusy}>Save</button>
                {#if member.title}
                  <button class="lt-btn lt-btn-sm" type="button" disabled={titleBusy} onclick={() => saveTitle(member, '')}>Remove</button>
                {/if}
                <button class="lt-btn lt-btn-sm" type="button" disabled={titleBusy} onclick={() => (titlingId = '')}>Cancel</button>
                <p class="setting-desc lt-muted title-note">
                  A label like Treasurer or Booking, shown beside their name here and on
                  their profile. It gives no powers. They're told and can remove it.
                  After that, only they can allow another.
                </p>
              </form>
            {/if}
          </li>
        {/each}
      </ul>
      {#if removalByVote}
        <p class="setting-desc lt-muted">This patch decides removals by vote. Proposing one lets an admin ban the person at once while the members vote.</p>
      {:else if openPatch}
        <p class="setting-desc lt-muted">This patch is open, so someone removed can rejoin right away. Ban them to keep them out.</p>
      {/if}
    {/if}
  </section>

  {#snippet banForm(person)}
    <div class="ban-form">
      <label class="lt-label" for="ban-until-{person.user_id}">Ban until</label>
      <input
        data-density="compact" class="lt-field ban-until"
        id="ban-until-{person.user_id}"
        type="date"
        min={minBanDate}
        bind:value={banUntil}
      />
      <span class="lt-muted ban-hint">{banUntil ? '' : 'No end'}</span>
      <ConfirmAction
        label="Ban"
        confirmLabel="Ban"
        variant="danger"
        onConfirm={() => banMember(person.user_id)}
      />
    </div>
  {/snippet}

  {#if trusted.length > 0}
    <section class="members-section">
      <h3 class="section-heading">Trusted contributors</h3>
      <p class="setting-desc lt-muted">
        They post their own events here without review. They are not members.
      </p>
      <ul class="member-list">
        {#each trusted as person (person.user_id)}
          <li class="stacked-row">
            <div class="lt-item member-row-main">
              <div class="lt-item-main member-info">
                <span class="member-name">{person.display_name || person.username}</span>
                <span class="lt-muted trusted-since">
                  {#if person.granted_by_name}Added by {person.granted_by_name}{' · '}{/if}{formatDay(person.granted_at)}
                </span>
                {#if invitedIds.has(person.user_id)}
                  <span class="lt-pill lt-tone-muted">invited</span>
                {/if}
              </div>
              <div class="lt-item-actions member-actions">
                {#if !invitedIds.has(person.user_id) && person.username}
                  <button
                    class="lt-btn lt-btn-secondary lt-btn-sm"
                    onclick={() => inviteFollower(person.username)}
                    disabled={inviting}
                  >Invite to join</button>
                {/if}
                <button
                  class="lt-btn lt-btn-secondary lt-btn-sm"
                  onclick={() => removeTrust(person.user_id)}
                  disabled={removingTrust === person.user_id}
                >Remove</button>
              </div>
            </div>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  <section class="members-section">
    <h3 class="section-heading">Followers</h3>
    <p class="setting-desc lt-muted">
      Followers see only this patch's events and public pages.
    </p>
    {#if loadingMembers}
      <Skeleton lines={2} height="0.9rem" />
    {:else if followers.length === 0}
      <p class="lt-muted">No followers yet.</p>
    {:else}
      <ul class="member-list">
        {#each followers as follower (follower.user_id)}
          <li class="stacked-row">
            <div class="lt-item member-row-main">
              <div class="lt-item-main member-info">
                <span class="member-name">{follower.display_name || follower.username}</span>
                {#if invitedIds.has(follower.user_id)}
                  <span class="lt-pill lt-tone-muted">invited</span>
                {/if}
              </div>
              <div class="lt-item-actions member-actions">
                {#if !invitedIds.has(follower.user_id) && follower.username}
                  <button
                    class="lt-btn lt-btn-secondary lt-btn-sm"
                    onclick={() => inviteFollower(follower.username)}
                    disabled={inviting}
                  >Invite</button>
                {/if}
                <button class="lt-btn lt-btn-danger lt-btn-sm" onclick={() => openBan(follower.user_id)} aria-expanded={banningId === follower.user_id}>
                  Ban
                </button>
              </div>
            </div>
            {#if banningId === follower.user_id}
              {@render banForm(follower)}
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  <PatchMembersBanned
    {slug}
    {bannedMembers}
    {loadingBanned}
    onChanged={() => Promise.all([loadMembers(), loadBannedMembers()])}
  />
</div>

<style>
  .setting-desc { font-size: 0.8rem; max-width: 42rem; }
  .trusted-since { font-size: 0.8rem; }

  .settings-members {
    max-width: var(--pw-measure-narrow);
  }

  .members-section {
    margin-bottom: 2rem;
  }

  .section-heading {
    font-size: 0.9rem;
    font-weight: 600;
    margin-bottom: 0.75rem;
    color: var(--color-text);
  }

  .member-list {
    list-style: none;
    padding: 0;
    margin: 0;
  }

  .member-row-main {
    padding: 0;
  }

  /* A member or follower row, with the ban form opening under it. */
  .stacked-row + .stacked-row {
    border-top: 1px solid var(--color-border);
  }

  .stacked-row > .member-row-main {
    padding: 0.6rem 0;
  }

  .member-info {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    min-width: 0;
  }

  .member-name {
    font-weight: 500;
    font-size: 0.9rem;
  }

  .council-note {
    font-size: 0.8rem;
    line-height: 1.5;
    margin: 0 0 0.75rem;
  }

  /* Fits "Follower". Chromium's styled select is as wide as the choice
     showing, so rows holding different roles drew their selects at
     different widths and the actions beside them did not line up. */
  .role-select {
    min-width: 7em;
  }

  .ban-form {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    padding: 0.25rem 0 0.6rem;
  }

  .ban-until {
    max-width: 11rem;
  }

  .ban-hint {
    font-size: 0.8rem;
  }

  .member-handle {
    font-size: 0.8rem;
  }

  .member-title {
    font-style: italic;
  }
  .title-declined {
    font-size: 0.85rem;
  }
  .title-form {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 0 0.75rem;
  }
  .title-input {
    max-width: 16rem;
  }
  .title-note {
    flex-basis: 100%;
    margin: 0;
  }
</style>
