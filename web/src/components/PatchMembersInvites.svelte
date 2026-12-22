<script>
  import { api } from '../lib/api.js';
  import { invitationNote, emailInviteNote, inviteLinkNote } from '../lib/invitations.js';
  import { showToast } from '../stores/toast.svelte.js';
  import InviteDialog from './InviteDialog.svelte';
  import ConfirmAction from './ConfirmAction.svelte';

  let { slug, patchName, invited, loadingMembers, onMembersChanged } = $props();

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
    onMembersChanged();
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

  async function rescindInvitation(userId) {
    try {
      await api(`nodes/${slug}/invitations/${userId}`, { method: 'DELETE' });
      showToast('Invitation rescinded', 'success');
      await onMembersChanged();
    } catch (err) {
      showToast(err.message || 'Could not rescind invitation', 'error');
    }
  }
</script>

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
    {patchName}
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

<style>
  .setting-desc { font-size: 0.8rem; max-width: 42rem; }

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

  .subheading {
    font-size: 0.82rem;
    font-weight: 600;
    color: var(--color-text-muted);
    margin: 1rem 0 0.4rem;
  }
</style>
