<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import PersonCard from '../components/PersonCard.svelte';
  import { invitationNote, emailInviteNote, inviteLinkNote } from '../lib/invitations.js';
  import InviteDialog from '../components/InviteDialog.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let patchName = $derived(patch.value.node?.name || '');
  let isMember = $derived(patch.value.isMember);
  let isAdmin = $derived(patch.value.isAdmin);
  let membershipRole = $derived(patch.value.membershipRole);
  let followerPermissions = $derived(patch.value.followerPermissions);
  let permissionDenied = $derived(membershipRole === 'follower' && followerPermissions?.members === false);

  // What this patch publishes (docs/adr/095), straight from the listing
  // that applied it — so the page can tell "no members yet" from "the list
  // is not public", which want opposite copy. An outsider is anyone who is
  // not in the room; a follower counts as one here, which is the single
  // place this setting lands somewhere a reader might not expect, and the
  // reason the withheld state says so rather than claiming the patch is
  // empty.
  let publicList = $state('everyone');
  let insider = $derived(isAdmin || membershipRole === 'member' || membershipRole === 'admin');
  let rosterWithheld = $derived(!insider && publicList === 'nobody');
  let adminsOnly = $derived(!insider && publicList === 'admins');

  let members = $state([]);
  let nextCursor = $state('');
  let loadingMore = $state(false);
  let loading = $state(true);

  // The header's counts come from the server, never from the loaded array:
  // the listing is paged, so counting what happened to arrive would report
  // the page size as the patch's size. They are also the ungated counts —
  // the same numbers the profile head above this page and the patch's quilt
  // tile state — so on a patch where somebody has hidden their membership
  // (docs/adr/006) or the roster is withheld (docs/adr/095), the count sits
  // above a shorter list on purpose. Do not derive it from `members`: that
  // is the bug that had the head saying 40 and this page saying 37.
  let memberCount = $state(0);
  let followerCount = $state(0);

  // Contact items (docs/adr/083) ride along only for a viewer who is in the
  // room, and only the items shared into this patch. A member sharing
  // nothing here is offered the way to, which is patch-first and lives in My
  // Patches — never on this page, because granting from a list of people is
  // not the decision anyone is making while reading one.
  //
  // Both facts come from the server, never the loaded array (#231): the
  // listing is paged, so asking `members` whether the viewer shares here
  // really asks "…among these twenty", and a member on page 4 was offered
  // nothing.
  let inRoom = $derived(membershipRole === 'member' || membershipRole === 'admin');
  let viewerSharesContact = $state(false);
  let anyContact = $state(false);

  // Outstanding invitations (docs/adr/098, F-048). The server sends them to
  // the patch's own admins and nobody else, under their own key, so an admin
  // who invited somebody can see on this page that she did. Listed below the
  // members and never counted with them: an invited person has not said yes.
  let invited = $state([]);
  // The other two ways in (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md):
  // addresses the quilt has emailed, and the patch's one invite link. Read
  // from their own endpoint, which answers the patch's admins alone, so
  // nobody else's page asks.
  let invitedEmails = $state([]);
  let inviteLink = $state(null);
  let inviteOpen = $state(false);
  let anyInvited = $derived(invited.length > 0 || invitedEmails.length > 0 || !!inviteLink);

  $effect(() => {
    if (slug && isAdmin) loadInvites();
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

  let offerSharing = $derived(inRoom && !viewerSharesContact);

  $effect(() => {
    if (slug) loadMembers();
  });

  async function loadMembers(after = '') {
    if (after) loadingMore = true;
    else loading = true;
    try {
      const q = after ? `?after=${encodeURIComponent(after)}` : '';
      const data = await api(`nodes/${slug}/members${q}`);
      const items = data.items || [];
      members = after ? [...members, ...items] : items;
      nextCursor = data.next_cursor || '';
      // Admins plus members, never followers (CONTEXT.md) — the two are
      // counted apart by the server and never summed.
      memberCount = data.member_count || 0;
      followerCount = data.follower_count || 0;
      // Sent only to a viewer in the room; absent means nothing to offer.
      viewerSharesContact = !!data.viewer_shares_contact;
      anyContact = !!data.any_contact_shared;
      publicList = data.public_member_list || 'everyone';
      // The whole list on every page, so the first answer is the answer.
      if (!after) invited = data.invited || [];
    } catch {
      if (!after) {
        members = [];
        nextCursor = '';
        memberCount = 0;
        followerCount = 0;
        viewerSharesContact = false;
        anyContact = false;
        publicList = 'everyone';
        invited = [];
      }
    } finally {
      loading = false;
      loadingMore = false;
    }
  }
</script>

{#if permissionDenied}
  <div class="lt-empty">
    <p class="lt-empty-title">This content is only visible to members.</p>
    <p class="lt-muted">Become a member to access the member list.</p>
  </div>
{:else}
<div class="members-page">
  {#if loading}
    <p class="lt-muted">Loading members...</p>
  {:else if rosterWithheld}
    <!-- The count is deliberately still here (docs/adr/095 decision 3): the
         quilt sizes this patch's tile by it, so withholding it on this one
         page would hide nothing and only make the page read as evasive. -->
    <div class="lt-empty">
      <p class="lt-empty-title">This patch doesn't publish its member list.</p>
      <p class="lt-muted">{memberCount === 1 ? '1 member' : `${memberCount} members`}.</p>
    </div>
  {:else if members.length === 0}
    <div class="lt-empty">
      <p class="lt-empty-title">No members yet.</p>
      {#if isAdmin}
        <button type="button" class="lt-btn lt-btn-primary" onclick={() => { inviteOpen = true; }}>Invite</button>
      {/if}
    </div>
  {:else}
    <div class="members-top">
    <div class="members-header">
      <span class="lt-muted">{memberCount === 1 ? '1 member' : `${memberCount} members`}{#if followerCount > 0}{' · '}{followerCount === 1 ? '1 following' : `${followerCount} following`}{/if}</span>
      {#if adminsOnly}
        <!-- Said once, above the list, because a list of three under a
             count of forty otherwise reads as a bug. -->
        <span class="lt-muted roster-note">Only this patch's admins are listed publicly.</span>
      {/if}
      {#if isAdmin}
        <!-- This page is the roster; roles, requests and invitations are
             changed one link away (F-056). Two tabs both called Members
             left admins thinking the controls did not exist. -->
        <a class="manage-link" href="/patches/{slug}/settings/members" onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/settings/members`); }}>Roles and requests</a>
      {/if}
    </div>
    {#if isAdmin}
      <button type="button" class="lt-btn lt-btn-primary lt-btn-sm invite-button" onclick={() => { inviteOpen = true; }}>Invite</button>
    {/if}
    </div>
    <!-- "Share yours with this patch in My Patches" had no noun and nothing
         above it supplied one when nobody had shared: the whole paragraph
         was that sentence. A member read it five times before tapping the
         link to find out what "yours" meant — "Share my *what*" — and a
         second read it twice and moved on without finding out.

         The empty case is the other half she named. A roster where nobody
         has shared looks identical to one where something is being
         withheld: "It is not that the site is hiding anyone from me. It is
         that we are all eight of us 'Not reachable' and the member list
         does not say so. It just shows nothing where something might have
         been." docs/adr/095 already accepted that argument for the roster,
         where the payload states the setting back so a client can tell "no
         members" from "withheld"; this is the same distinction one column
         over. Either way the first sentence now names the thing, so
         "yours" has an antecedent by the time it is read. -->
    {#if offerSharing}
      <p class="lt-muted contact-offer">
        {#if anyContact}
          Contact details here are shared only with this patch's admins and members.
        {:else}
          Nobody here has shared contact details with this patch yet.
        {/if}
        Share yours in
        <a href="/settings/patches" onclick={(e) => { e.preventDefault(); navigate('/settings/patches'); }}>My Patches</a>.
      </p>
    {/if}
    <ul class="member-list">
      {#each members as member (member.user_id)}
        <li class="member-row">
          <div class="member-main">
            <!-- One rendering of a person, wherever they are named: the card
                 carries the shared items, so the list stays a list. -->
            <span class="member-name">
              <PersonCard person={member} role={member.role} />
              <!-- A name set for this patch is not a second identity, so the
                   handle sits beside it
                   (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md). -->
              {#if member.patch_name}
                <span class="lt-muted member-handle">@{member.username}</span>
              {/if}
            </span>
            <span class="member-marks">
              <span class="lt-pill">{member.role}</span>
              <!-- A label the patch's admins gave: it grants nothing, so it
                   sits beside the role and never replaces it. -->
              {#if member.title}
                <span class="lt-pill member-title" title="A title from this patch. A label only, no powers.">{member.title}</span>
              {/if}
              {#if (member.contact || []).length > 0}
                <span class="reachable" title="Shares contact details with this patch">reachable</span>
              {/if}
            </span>
          </div>
        </li>
      {/each}
    </ul>
    {#if nextCursor}
      <button
        class="lt-btn lt-btn-secondary lt-btn-sm load-more"
        disabled={loadingMore}
        onclick={() => loadMembers(nextCursor)}
      >{loadingMore ? 'Loading...' : 'Load more'}</button>
    {/if}
    {#if isAdmin && anyInvited}
      <section class="invited-section">
        <h3 class="invited-heading">Invited</h3>
        <ul class="member-list">
          {#each invited as person (person.user_id)}
            <li class="member-row">
              <div class="member-main">
                <span class="member-name">{person.display_name || person.username}</span>
                <span class="lt-muted invited-note">{invitationNote(person)}</span>
              </div>
            </li>
          {/each}
          {#each invitedEmails as row (row.id)}
            <li class="member-row">
              <div class="member-main">
                <span class="member-name">{row.email}</span>
                <span class="lt-muted invited-note">{emailInviteNote(row)}</span>
              </div>
            </li>
          {/each}
          {#if inviteLink}
            <li class="member-row">
              <div class="member-main">
                <span class="member-name">Invite link</span>
                <span class="lt-muted invited-note">{inviteLinkNote(inviteLink)}</span>
              </div>
            </li>
          {/if}
        </ul>
      </section>
    {/if}
  {/if}
  {#if isAdmin}
    <InviteDialog
      open={inviteOpen}
      onClose={() => { inviteOpen = false; }}
      onChanged={invitesChanged}
      {slug}
      {patchName}
    />
  {/if}
</div>
{/if}

<style>

  /* The counts on the left, Invite at the top right, where an admin looks
     for the way to add somebody. */
  .members-top {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.75rem;
  }

  .invite-button {
    flex: none;
  }


  .members-header {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    margin-bottom: 0.75rem;
    font-size: 0.85rem;
  }

  .roster-note {
    font-size: 0.8rem;
  }

  .manage-link {
    font-size: 0.85rem;
    align-self: flex-start;
  }

  .invited-section {
    margin-top: 1.5rem;
  }

  .invited-heading {
    font-size: 0.75rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--color-text-muted);
    margin-bottom: 0.25rem;
  }

  .invited-note {
    font-size: 0.8rem;
  }

  .member-list {
    list-style: none;
    padding: 0;
  }

  .member-row {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    padding: 0.6rem 0;
    border-bottom: 1px solid var(--color-border);
    font-size: 0.9rem;
  }

  /* Name on the left, every mark on the right: space-between across three
     children strands the middle one. */
  .member-main {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.5rem;
  }

  .member-marks {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    flex: 0 0 auto;
  }




  .contact-offer {
    font-size: 0.85rem;
    margin-bottom: 0.75rem;
  }

  .member-row:last-child {
    border-bottom: none;
  }

  .load-more {
    margin-top: 0.75rem;
  }

  .member-name {
    font-weight: 500;
    color: var(--color-text);
    text-decoration: none;
  }

  .member-name:hover {
    color: var(--color-primary);
  }

  /* A quiet mark that this person can be reached here, so the list still
     says who is reachable without spelling out how — the how is in the card
     (docs/adr/083). */
  .reachable {
    font-size: 0.75rem;
    color: var(--color-text-muted, #666);
    border: 1px solid var(--color-border);
    border-radius: 999px;
    padding: 0.05rem 0.4rem;
  }


  .member-handle {
    font-size: 0.8rem;
    margin-left: 0.35rem;
  }

  .member-title {
    font-style: italic;
  }
</style>
