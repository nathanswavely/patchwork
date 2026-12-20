<script>
  /**
   * The relationship row (CONTEXT.md "Relationship row", docs/adr/042): the
   * one thing on a patch's public face that is a control rather than a
   * glimpse. It states where the viewer stands and offers the next rung,
   * and holds nothing else — navigation, contribution, and moderation all
   * live elsewhere on the page.
   *
   * At most two controls in any state: a standing control whose menu holds
   * the exit, and the next rung if there is one. Mounted by both the patch
   * profile and the workspace cluster, because the two surfaces each grew
   * their own copy of this logic and had already drifted apart.
   */
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { getInvitations, getMemberships } from '../stores/memberships.svelte.js';
  import JoinSheet from './JoinSheet.svelte';
  import YouInPatchSheet from './YouInPatchSheet.svelte';
  import { ltMenu } from '../lib/lt.js';
  import { CaretDown, Heart, UsersThree, Wrench } from 'phosphor-svelte';

  let {
    slug = '',
    node = null,
    isUnclaimed = false,
    isBanned = false,
    membershipRole = '',
    requestPending = false,
    invited = false,
    liningStatus = '',
    onChanged = () => {},
    size = 'md',
  } = $props();

  let joining = $state(false);
  let joinSheetOpen = $state(false);
  let menuEl = $state(null);

  /**
   * Standing reads from the membership row and never from is_admin: an
   * instance admin can manage any patch without standing in it (nodes.go),
   * and this row states relationship, not permission. The role marks match
   * CONTEXT.md — heart / three users / wrench.
   */
  const STANDING = {
    follower: { label: 'Following', icon: Heart, exit: 'Unfollow' },
    member: { label: 'Member', icon: UsersThree, exit: 'Leave' },
    admin: { label: 'Admin', icon: Wrench, exit: 'Leave' },
  };
  let standing = $derived(STANDING[membershipRole] || null);

  /**
   * What the standing menu offers above the exit (F-026). First, for every
   * standing, the sheet that holds what this person controls about
   * themselves here (GitHub issue 567): the name they go by, whether they
   * are listed, what the patch may tell them, what contact it can read.
   * Those used to be two links out to account settings, which is the wrong
   * place to decide how you appear in the patch you are looking at. An
   * admin's Settings and Notifications stay beside it, because those are
   * the patch's own and the role runs them.
   */
  let standingLinks = $derived(
    membershipRole === 'admin'
      ? [
          { label: 'Settings', href: `/patches/${slug}/settings` },
          { label: 'Notifications', href: `/patches/${slug}/settings/notifications` },
        ]
      : []
  );

  // The caller's own row of me/nodes for this patch. The sheet edits it in
  // place, so the store other surfaces read stays current.
  let ownRow = $derived(
    getMemberships().find((m) => m.node_slug === slug && m.status === 'active') || null
  );
  let youSheetOpen = $state(false);

  /**
   * A membership request nobody has answered yet. It is not standing, so it
   * gets its own control rather than a fourth entry in STANDING: there is
   * nothing to exit, and the label reports a wait instead of a relationship.
   *
   * It sits beside standing rather than in place of it
   * (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md). A follower who
   * asks is still following, so they see Following and Membership requested
   * side by side; somebody who asked without following sees Follow and
   * Membership requested, and can follow while they wait. The request
   * occupies the rung's place, because it is the rung, asked for.
   *
   * Without it this row would offer Become a member to someone who has
   * already asked, and the server refuses that with a 409 ("membership
   * request already pending"). The person who asked five minutes ago would
   * see the same page they saw before asking.
   */
  let awaiting = $derived(requestPending && !isBanned);
  let requestMenuEl = $state(null);

  // The rung renders only where it can succeed (docs/adr/042). Unclaimed
  // patches take followers only, and invite_only rejects the request
  // outright (memberships.go) — an absent door beats a 403 at the end of a
  // ceremony.
  //
  // A patch that has moved is the same rule again (docs/adr/090): the server
  // declines both rungs and answers with the new address, and the banner
  // directly above this row has already said so. Standing itself stays —
  // somebody who is already in this patch keeps the control that lets them
  // leave it.
  let hasMoved = $derived(!!node?.moved_to);

  /**
   * An invitation nobody has answered (docs/adr/098). The requester's
   * mirror image, and shaped the other way round: a request waits on the
   * admin, so it rests behind a menu; an invitation waits on this person,
   * so its two answers sit in the open where Follow would be. Not standing
   * — no role mark, nothing to exit — and gone the moment either is
   * pressed. Hidden on a moved patch for the reason the rungs are: accept
   * is a join, and the server declines those there.
   *
   * A follower can hold one, beside the follow
   * (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md), so it is
   * withheld only from a member or admin, who has nothing to be asked into.
   * A follower sees Following and the two answers side by side; Decline
   * leaves them following. Somebody invited without following sees the
   * answers where Follow would be, as before.
   */
  let invitedHere = $derived(
    invited && membershipRole !== 'member' && membershipRole !== 'admin' && !isBanned && !hasMoved
  );

  // Who made the invitation, from the invitee's own list
  // (users/me/invitations). Blank for an invitation older than the record
  // of its inviter, which keeps the sentence that names nobody.
  let inviterName = $derived.by(() => {
    if (!invitedHere) return '';
    const by = getInvitations().find((i) => i.node_slug === slug)?.invited_by;
    return by?.display_name || by?.username || '';
  });

  let canBecomeMember = $derived(
    !hasMoved &&
    !isUnclaimed &&
    !awaiting &&
    !invitedHere &&
    node?.membership_policy !== 'invite_only' &&
    membershipRole !== 'member' &&
    membershipRole !== 'admin'
  );

  let btnSize = $derived(size === 'sm' ? 'lt-btn-sm' : '');

  // Signed in, JoinSheet says "Send request". Signed out, the button goes
  // straight to sign-in, so this is the only place that can say joining
  // here is a request before someone makes an account for it (F-034).
  let requestNote = $derived(
    canBecomeMember && !isLoggedIn() && node?.membership_policy === 'approval_required'
  );

  function openJoinSheet() {
    if (!isLoggedIn()) { navigate('/login'); return; }
    joinSheetOpen = true;
  }

  // `listed` is the sheet's listing choice, sent with the join so the
  // membership is never listed for a moment before it is hidden.
  async function handleJoin(message, listed = true) {
    joining = true;
    try {
      const result = await api(`nodes/${slug}/join`, {
        method: 'POST',
        body: message ? { message, visible: listed } : { visible: listed },
      });
      await onChanged();
      // One wording for one event — the profile and the shell used to
      // disagree here ("Now a member" vs "You are now a member").
      showToast(result.status === 'pending' ? 'Membership request sent' : 'You are now a member', 'success');
    } catch (e) {
      showToast(e.message || 'Could not join', 'error');
    } finally {
      joining = false;
      joinSheetOpen = false;
    }
  }

  async function handleFollow() {
    if (!isLoggedIn()) { navigate('/login'); return; }
    joining = true;
    try {
      await api(`nodes/${slug}/join`, { method: 'POST', body: { role: 'follower' } });
      await onChanged();
      showToast('Following patch', 'success');
    } catch (e) {
      showToast(e.message || 'Could not follow', 'error');
    } finally {
      joining = false;
    }
  }

  // Retracting a request nobody answered. Its own endpoint, not leave with
  // a different label: leave takes active rows only, because nobody
  // admitted this person and there is no community to exit
  // (memberships.go, WithdrawMembershipRequest). It sits in the same menu
  // as the exits for the same reason they do — one deliberate step.
  async function handleWithdraw() {
    joining = true;
    try {
      await api(`nodes/${slug}/withdraw`, { method: 'POST' });
      await onChanged();
      showToast('Request withdrawn', 'info');
    } catch (e) {
      showToast(e.message || 'Could not withdraw request', 'error');
    } finally {
      joining = false;
    }
  }

  // The two answers to an invitation (docs/adr/098). Their own endpoints,
  // not join and leave: accept is the one write that makes a member out of
  // an invited row, and decline deletes a row that was never a membership —
  // leave would refuse it, and the audit log should say "declined", not
  // "left". Pressing the ordinary Join would also accept (JoinNode), but
  // this row never offers it to an invited person: the answer deserves its
  // own word.
  async function handleAccept() {
    joining = true;
    try {
      await api(`nodes/${slug}/invitations/accept`, { method: 'POST' });
      await onChanged();
      showToast('You are now a member', 'success');
    } catch (e) {
      showToast(e.message || 'Could not accept invitation', 'error');
    } finally {
      joining = false;
    }
  }

  async function handleDecline() {
    joining = true;
    try {
      await api(`nodes/${slug}/invitations/decline`, { method: 'POST' });
      await onChanged();
      showToast('Invitation declined', 'info');
    } catch (e) {
      showToast(e.message || 'Could not decline invitation', 'error');
    } finally {
      joining = false;
    }
  }

  // The exit lives in the standing menu, so it costs one deliberate step.
  // Leaving as a patch's only admin is refused by the server (409) — the
  // message it returns is the one worth showing.
  async function handleLeave() {
    const wasFollower = membershipRole === 'follower';
    joining = true;
    try {
      await api(`nodes/${slug}/leave`, { method: 'POST' });
      await onChanged();
      showToast(wasFollower ? 'Unfollowed patch' : 'Left patch', 'info');
    } catch (e) {
      showToast(e.message || 'Could not leave', 'error');
    } finally {
      joining = false;
    }
  }
</script>

<div class="relationship-row">
  {#if isBanned}
    <span class="banned-notice">Removed from this community</span>
  {:else}
    {#if standing}
      {@const Icon = standing.icon}
      <div class="standing-container">
        <button
          class="standing"
          class:sm={size === 'sm'}
          disabled={joining}
          use:ltMenu={{ list: menuEl }}
        >
          <!-- The role mark is decoration beside the word; phosphor renders
               role="img" with no name, which leaves the button unnamed to a
               screen reader unless the icons are hidden outright. -->
          <span class="standing-mark" aria-hidden="true"><Icon size={size === 'sm' ? 13 : 15} weight="duotone" /></span>
          <span>{standing.label}</span>
          <span class="standing-mark" aria-hidden="true"><CaretDown size={11} weight="bold" /></span>
        </button>
        <!-- The chip names what you are, so its menu holds what that lets
             you change, with the way out last (F-026). It held only Leave,
             and seven of eight people who opened it went looking for
             their settings there and found the exit. -->
        <div class="lt-popover lt-menu standing-menu" bind:this={menuEl}>
          {#if ownRow}
            <button class="lt-menu-item" onclick={() => { youSheetOpen = true; }}>You in this patch</button>
          {/if}
          {#each standingLinks as link (link.href)}
            <a class="lt-menu-item" href={link.href} onclick={(e) => { e.preventDefault(); navigate(link.href); }}>{link.label}</a>
          {/each}
          <div class="lt-menu-divider"></div>
          <button class="lt-menu-item" onclick={handleLeave} disabled={joining}>{standing.exit}</button>
        </div>
      </div>
    {:else if !invitedHere && !hasMoved}
      <button class="lt-btn lt-btn-primary {btnSize}" onclick={handleFollow} disabled={joining}>Follow</button>
    {/if}

    {#if invitedHere}
      <!-- Waiting on this person, not on an admin: both answers in the
           open, where Follow would otherwise be, or beside Following for a
           follower, whose follow the answer does not touch. -->
      <div class="invited-row">
        <!-- Says who asked (F-044): "invited" with nobody behind it left
             the person guessing which admin, or whether anyone had. -->
        <span class="invited-label">{inviterName ? `${inviterName} invited you to join` : "You've been invited to join"}</span>
        <button class="lt-btn lt-btn-primary {btnSize}" onclick={handleAccept} disabled={joining}>Accept</button>
        <button class="lt-btn lt-btn-secondary {btnSize}" onclick={handleDecline} disabled={joining}>Decline</button>
      </div>
    {/if}

    {#if awaiting}
      <!-- Same shape as a standing control, and for the same reason: what
           undoes this is one deliberate step behind a menu, not a button
           sitting next to the thing it undoes. It is not standing, so it
           wears no role mark and its own muted type. It has its own menu
           element, because a follower who asked has the standing menu
           right beside it. -->
      <div class="standing-container">
        <button
          class="standing awaiting"
          class:sm={size === 'sm'}
          disabled={joining}
          use:ltMenu={{ list: requestMenuEl }}
        >
          <span>Membership requested</span>
          <span class="standing-mark" aria-hidden="true"><CaretDown size={11} weight="bold" /></span>
        </button>
        <div class="lt-popover lt-menu standing-menu" bind:this={requestMenuEl}>
          <button class="lt-menu-item" onclick={handleWithdraw} disabled={joining}>Withdraw request</button>
        </div>
      </div>
    {/if}

    {#if canBecomeMember}
      <button
        class="lt-btn {standing ? 'lt-btn-primary' : 'lt-btn-secondary'} {btnSize}"
        onclick={openJoinSheet}
        disabled={joining}
      >Become a member</button>
    {/if}
    {#if requestNote}
      <span class="request-note">Joining is a request a patch admin answers.</span>
    {/if}
  {/if}
</div>

<JoinSheet
  open={joinSheetOpen}
  onClose={() => { joinSheetOpen = false; }}
  onConfirm={handleJoin}
  slug={slug}
  patchName={node?.name || ''}
  membershipPolicy={node?.membership_policy || 'open'}
  liningStatus={liningStatus}
  submitting={joining}
/>

<YouInPatchSheet
  open={youSheetOpen}
  onClose={() => { youSheetOpen = false; }}
  membership={ownRow}
  onLeave={handleLeave}
  onChanged={onChanged}
/>

<style>
  .relationship-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  /* Its own line under the buttons, in the row's muted register. */
  .request-note {
    flex-basis: 100%;
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }

  .banned-notice {
    font-size: 0.85rem;
    color: var(--color-error);
    font-weight: 500;
  }

  /* An invitation waiting on this person: the label is a state, in the
     requester's muted register; the answers beside it are the row's
     ordinary buttons. Wraps on a narrow container rather than squeezing. */
  .invited-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .invited-label {
    font-size: 0.85rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  /* Waiting on an answer: the standing control's shape, in the register of
     a state rather than a standing — muted and italic, no role mark. */
  .standing.awaiting {
    font-weight: 500;
    font-style: italic;
    color: var(--color-text-muted);
  }

  /* --- Standing control: the resting form of where you stand --- */
  /* Liquid Textile's menu (ltMenu), which flips above the button when
     there is no room below (the docked sheet at rest). */
  .standing-container {
    position: relative;
    --lt-z-menu: 60;
  }

  .standing {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.45rem 0.7rem;
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--color-text);
    background: var(--color-overlay);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: background 120ms ease;
    min-height: var(--lt-target);
  }

  .standing-mark {
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
  }

  .standing.sm {
    padding: 0.3rem 0.55rem;
    font-size: 0.8rem;
  }

  .standing:hover {
    background: var(--color-border);
  }
</style>
