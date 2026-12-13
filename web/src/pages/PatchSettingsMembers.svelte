<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { formatDay } from '../lib/datetime.js';
  import { invitationNote, emailInviteNote, inviteLinkNote } from '../lib/invitations.js';
  import InviteDialog from '../components/InviteDialog.svelte';
  import { refreshUnread } from '../stores/notifications.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { getUser } from '../stores/auth.svelte.js';
  import { navigate } from '../stores/router.svelte.js';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import Skeleton from '../components/Skeleton.svelte';
  import SegmentedControl from '../components/SegmentedControl.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  // Who appears in the patch's public member list (docs/adr/095). A patch
  // can be findable without being enumerable, and this is where the group
  // says so once instead of asking every member to hide themselves one at
  // a time. It only ever subtracts: a member who hid stays hidden at
  // 'everyone' (docs/adr/006), and nothing here can put them back.
  //
  // Defaulted to the closed value here as well as on the server
  // (docs/adr/2026-09-18-the-default-should-match-the-assumption.md): a
  // fallback of 'everyone' would show a patch its roster was public during
  // the moment before the node payload lands, which is the exact false
  // reassurance this whole change exists to remove.
  let publicList = $state('nobody');
  // The sibling control, over the patch's deliberation rather than its
  // roster. Two options, not three: a nomination names its subject in its
  // own title, so there is nothing coherent between open and closed.
  let publicRecord = $state('nobody');
  let hydrated = false;
  $effect(() => {
    if (node && !hydrated) {
      publicList = node.public_member_list || 'nobody';
      publicRecord = node.public_governance_record || 'nobody';
      hydrated = true;
    }
  });

  async function setPublicRecord(v) {
    const prev = publicRecord;
    publicRecord = v;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { public_governance_record: v } });
      showToast({
        everyone: 'Anyone can read the proposals and decisions here, and follow them in a feed',
        nobody: 'Proposals and decisions are no longer public',
      }[v], 'success');
      patch.value.reload();
    } catch (e) {
      publicRecord = prev;
      showToast(e.message || 'Failed to save', 'error');
    }
  }

  async function setPublicList(v) {
    const prev = publicList;
    publicList = v;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { public_member_list: v } });
      showToast({
        everyone: 'Anyone can see who is in this patch',
        admins: 'Only admins are listed publicly now',
        nobody: 'The member list is no longer public',
      }[v], 'success');
      patch.value.reload();
    } catch (e) {
      publicList = prev;
      showToast(e.message || 'Failed to save', 'error');
    }
  }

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
  let pendingMembers = $state([]);
  let loadingPending = $state(true);
  let bannedMembers = $state([]);
  let loadingBanned = $state(true);
  let showBanned = $state(false);

  // Track pending role changes per user (explicit save)
  let roleEdits = $state({});

  $effect(() => {
    if (slug) {
      loadMembers();
      loadPendingMembers();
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

  // The other two ways in
  // (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md): addresses the
  // quilt has emailed and the patch's invite link. The Invite dialog makes
  // them; this page lists them and takes them back.
  let invitedEmails = $state([]);
  let inviteLink = $state(null);
  let inviteOpen = $state(false);

  $effect(() => {
    if (slug) loadInvites();
  });

  async function loadInvites() {
    try {
      const data = await api(`nodes/${slug}/invites`);
      invitedEmails = data.emails || [];
      inviteLink = data.link || null;
    } catch {
      invitedEmails = [];
      inviteLink = null;
    }
  }

  function invitesChanged() {
    loadInvites();
    loadMembers();
  }

  async function rescindEmail(id) {
    try {
      const data = await api(`nodes/${slug}/invite-emails/${id}`, { method: 'DELETE' });
      invitedEmails = data.emails || [];
      showToast('Invitation rescinded', 'success');
    } catch (err) {
      showToast(err.message || 'Could not rescind invitation', 'error');
    }
  }

  async function endInviteLink() {
    try {
      const data = await api(`nodes/${slug}/invite-link`, { method: 'DELETE' });
      inviteLink = data.link || null;
      showToast('Link turned off', 'success');
    } catch (err) {
      showToast(err.message || 'Could not turn the link off', 'error');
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

  async function rescindInvitation(userId) {
    try {
      await api(`nodes/${slug}/invitations/${userId}`, { method: 'DELETE' });
      showToast('Invitation rescinded', 'success');
      await loadMembers();
    } catch (err) {
      showToast(err.message || 'Could not rescind invitation', 'error');
    }
  }

  async function loadPendingMembers() {
    loadingPending = true;
    try {
      pendingMembers = await allPages(`nodes/${slug}/members`, { status: 'pending' });
    } catch {
      pendingMembers = [];
    } finally {
      loadingPending = false;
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

  async function liftBan(member) {
    try {
      await api(`nodes/${slug}/members/${member.user_id}`, {
        method: 'PATCH',
        body: { status: 'left' },
      });
      showToast('Ban lifted', 'success');
      await Promise.all([loadMembers(), loadBannedMembers()]);
    } catch (e) {
      showToast(e.message || 'Failed to lift the ban', 'error');
    }
  }

  // Tomorrow where the admin is, the earliest end a ban can have.
  function localDay(d) {
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  }
  let minBanDate = $derived(localDay(new Date(Date.now() + 86400000)));

  async function approveMember(userId) {
    try {
      await api(`nodes/${slug}/members/${userId}`, {
        method: 'PATCH',
        body: { status: 'active' },
      });
      showToast('Member approved', 'success');
      // The server took the request's line out of every admin's bell
      // (F-045), so the badge is reconciled now rather than on the poll.
      await Promise.all([loadMembers(), loadPendingMembers(), refreshUnread()]);
    } catch (e) {
      showToast(e.message || 'Failed to approve member', 'error');
    }
  }

  async function rejectMember(userId) {
    try {
      await api(`nodes/${slug}/members/${userId}`, {
        method: 'PATCH',
        body: { status: 'left' },
      });
      showToast('Request rejected', 'success');
      await Promise.all([loadMembers(), loadPendingMembers(), refreshUnread()]);
    } catch (e) {
      showToast(e.message || 'Failed to reject member', 'error');
    }
  }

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
  <section class="members-section">
    <h3 class="section-heading">Public member list</h3>
    <div class="setting-row">
      <div class="setting-info">
        <!-- Two things the control cannot show on its face, and each of
             them changes whether an admin's choice does what they think. The
             count one matters most against the "Nobody" label, which would
             otherwise read as hiding the number too (docs/adr/095). -->
        <span class="setting-desc lt-muted">
          Who a visitor sees listed. Admins and members always see everyone. The member count stays public either way.
        </span>
      </div>
      <SegmentedControl
        options={[
          { value: 'everyone', label: 'Everyone' },
          { value: 'admins', label: 'Admins only' },
          { value: 'nobody', label: 'Nobody' },
        ]}
        value={publicList}
        label="Who appears in the public member list"
        onchange={setPublicList}
      />
    </div>
  </section>

  <section class="members-section">
    <h3 class="section-heading">Public governance record</h3>
    <div class="setting-row">
      <div class="setting-info">
        <!-- Two sentences, matching the roster control beside it. A third
             once named charters as out of scope; cut, because the control
             sits under Members rather than Documents and the word
             "proposals" is doing that work already. -->
        <span class="setting-desc lt-muted">
          Who can read the proposals here, the discussion under them, and decisions recorded from meetings. Admins and members always can. Everyone else can also follow the proposals in a feed; copies others have already fetched stay with them if you close it later.
        </span>
      </div>
      <SegmentedControl
        options={[
          { value: 'everyone', label: 'Everyone' },
          { value: 'nobody', label: 'Members only' },
        ]}
        value={publicRecord}
        label="Who can read the governance record"
        onchange={setPublicRecord}
      />
    </div>
  </section>

  <!-- Pending Requests -->
  <section class="members-section">
    <h3 class="section-heading">Pending Requests</h3>

    {#if loadingPending}
      <Skeleton lines={2} height="0.9rem" />
    {:else if pendingMembers.length === 0}
      <p class="lt-muted">No pending requests.</p>
    {:else}
      <ul class="member-list">
        {#each pendingMembers as member (member.user_id)}
          <li class="pending-row">
            <div class="lt-item member-row-main">
              <div class="lt-item-main member-info">
                <span class="member-name">{member.display_name || member.username}</span>
                <span class="lt-pill lt-tone-warning">pending</span>
                <!-- A follower's request sits beside their follow
                     (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
                     Rejecting it leaves them following, which is worth
                     knowing before answering. -->
                {#if member.role === 'follower'}
                  <span class="lt-pill" title="Already follows this patch. Rejecting the request leaves them following.">follows</span>
                {/if}
              </div>
              <div class="lt-item-actions member-actions">
                <ConfirmAction
                  label="Approve"
                  confirmLabel="Approve"
                  variant="default"
                  onConfirm={() => approveMember(member.user_id)}
                />
                <ConfirmAction
                  label="Reject"
                  confirmLabel="Reject"
                  variant="danger"
                  onConfirm={() => rejectMember(member.user_id)}
                />
              </div>
            </div>
            {#if member.join_message}
              <!-- The join sheet's optional intro note (docs/adr/040) — quoted, never editable here. -->
              <p class="join-message">&ldquo;{member.join_message}&rdquo;</p>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  <!-- Invitations (docs/adr/098). Above the roster because it is how the
       roster grows on an invite-only patch; on any other it is one more
       way in, and costs the same. -->
  <section class="members-section">
    <h3 class="section-heading">Invite a member</h3>
    <!-- The three ways to ask are in one dialog, the same one the Members
         page opens (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md). -->
    <p class="setting-desc lt-muted">By username, by email, or with a link you share. Nobody joins until they accept.</p>
    <div>
      <button class="lt-btn lt-btn-primary lt-btn-sm" type="button" onclick={() => { inviteOpen = true; }}>Invite</button>
    </div>
    <InviteDialog
      open={inviteOpen}
      onClose={() => { inviteOpen = false; }}
      onChanged={invitesChanged}
      {slug}
      patchName={node?.name || ''}
    />

    {#if !loadingMembers && (invited.length > 0 || invitedEmails.length > 0 || inviteLink)}
      <h4 class="subheading">Invited</h4>
      <ul class="member-list">
        {#each invited as person (person.user_id)}
          <li class="lt-item member-row">
            <div class="lt-item-main member-info">
              <span class="member-name">{person.display_name || person.username}</span>
              <span class="lt-pill lt-tone-muted">invited</span>
              <span class="lt-muted invited-note">{invitationNote(person)}</span>
            </div>
            <div class="lt-item-actions member-actions">
              <ConfirmAction
                label="Rescind"
                confirmLabel="Rescind"
                variant="danger"
                onConfirm={() => rescindInvitation(person.user_id)}
              />
            </div>
          </li>
        {/each}
        {#each invitedEmails as row (row.id)}
          <li class="lt-item member-row">
            <div class="lt-item-main member-info">
              <span class="member-name">{row.email}</span>
              <span class="lt-pill lt-tone-muted">invited</span>
              <span class="lt-muted invited-note">{emailInviteNote(row)}</span>
            </div>
            <div class="lt-item-actions member-actions">
              <ConfirmAction
                label="Rescind"
                confirmLabel="Rescind"
                variant="danger"
                onConfirm={() => rescindEmail(row.id)}
              />
            </div>
          </li>
        {/each}
        {#if inviteLink}
          <li class="lt-item member-row">
            <div class="lt-item-main member-info">
              <span class="member-name">Invite link</span>
              <span class="lt-pill lt-tone-muted">on</span>
              <span class="lt-muted invited-note">{inviteLinkNote(inviteLink)}</span>
            </div>
            <div class="lt-item-actions member-actions">
              <ConfirmAction
                label="Turn off"
                confirmLabel="Turn off"
                variant="danger"
                onConfirm={endInviteLink}
              />
            </div>
          </li>
        {/if}
      </ul>
    {/if}
  </section>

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

  <!-- Banned Members -->
  {#if bannedMembers.length > 0 || showBanned}
    <section class="members-section">
      <button class="section-toggle" onclick={() => showBanned = !showBanned}>
        <h3 class="section-heading">
          Banned ({bannedMembers.length})
          <span class="toggle-caret">{showBanned ? '\u25B2' : '\u25BC'}</span>
        </h3>
      </button>

      {#if showBanned}
        {#if loadingBanned}
          <Skeleton lines={2} height="0.9rem" />
        {:else if bannedMembers.length === 0}
          <p class="lt-muted">Nobody is banned.</p>
        {:else}
          <ul class="member-list">
            {#each bannedMembers as member (member.user_id)}
              <li class="lt-item member-row">
                <div class="lt-item-main member-info">
                  <span class="member-name">{member.display_name || member.username}</span>
                  <span class="lt-pill lt-tone-error">banned</span>
                  {#if member.interim_proposal_id}
                    <a
                      class="lt-muted ban-note"
                      href="/patches/{slug}/governance/{member.interim_proposal_id}"
                      onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/${member.interim_proposal_id}`); }}
                    >while the members vote</a>
                  {:else if member.banned_until}
                    <span class="lt-muted ban-note">until {formatDay(member.banned_until)}</span>
                  {/if}
                </div>
                <div class="lt-item-actions member-actions">
                  <ConfirmAction
                    label="Lift ban"
                    confirmLabel="Lift ban"
                    variant="default"
                    onConfirm={() => liftBan(member)}
                  />
                </div>
              </li>
            {/each}
          </ul>
        {/if}
      {/if}
    </section>
  {/if}
</div>

<style>
  /* The list control sits above the roster it governs: stacked, because the
     sentence explaining it is longer than a row can hold beside a control. */
  .setting-row {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.6rem;
  }
  .setting-info { display: flex; flex-direction: column; gap: 0.1rem; }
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

  /* A row is Liquid Textile's .lt-item: the name keeps 14rem and the
     actions wrap under it when they cannot sit beside it, by the row's own
     width. A pending request is the row with its join note under it. */
  .pending-row {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.6rem 0;
  }

  .pending-row + .pending-row {
    border-top: 1px solid var(--color-border);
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

  .join-message {
    font-size: 0.85rem;
    font-style: italic;
    color: var(--color-text-muted);
    margin: 0;
    padding-left: 0.1rem;
  }

  .member-info {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    min-width: 0;
  }

  .invited-note {
    font-size: 0.8rem;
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

  /* Invitations: the field and its button on one line, the list below. */


  .subheading {
    font-size: 0.82rem;
    font-weight: 600;
    color: var(--color-text-muted);
    margin: 1rem 0 0.4rem;
  }

  /* Invited is a wait, not a standing: the muted overlay, not a colour. */

  .section-toggle {
    border: none;
    background: none;
    padding: 0;
    cursor: pointer;
    width: 100%;
    text-align: left;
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

  .ban-hint,
  .ban-note {
    font-size: 0.8rem;
  }

  .toggle-caret {
    font-size: 0.7rem;
    color: var(--color-text-muted);
    margin-left: 0.25rem;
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
