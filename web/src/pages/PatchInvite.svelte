<script>
  /**
   * The page a patch's invite link opens, shared or emailed
   * (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).
   *
   * Opening it spends nothing and admits nobody. It says which patch and who
   * invited, sends a signed-out reader to sign in or make an account and
   * brings them back, and then offers the one button that joins, with the
   * listing choice the join sheet gives
   * (docs/adr/2026-12-07-joining-says-where-you-are-listed.md).
   *
   * A link never makes an account. On a quilt that takes new accounts by
   * invitation only it therefore says so and offers sign-in alone. Public,
   * because the person it is for often has no session yet.
   */
  import { api } from '../lib/api.js';
  import { getParams, navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import { getInstanceName, getInviteOnly } from '../stores/quilt.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import MovedNotice from '../components/MovedNotice.svelte';

  let token = $derived(getParams().token || '');
  let instanceName = $derived(getInstanceName());
  let inviteOnly = $derived(getInviteOnly());

  let loading = $state(true);
  let gone = $state(false);
  let failed = $state(false);
  let invite = $state(null);
  let joining = $state(false);
  let joinError = $state('');
  // Listed unless the person says otherwise, as on the join sheet.
  let listed = $state(true);

  $effect(() => {
    // Read again once the session is known: the answer carries the
    // reader's own standing.
    if (token && isAuthChecked()) load(token, isLoggedIn());
  });

  async function load(t) {
    loading = true;
    gone = false;
    failed = false;
    try {
      invite = await api(`patch-invites/${t}`);
    } catch (e) {
      if (e.status === 404) gone = true;
      else failed = true;
    } finally {
      loading = false;
    }
  }

  let node = $derived(invite?.node || {});
  let patchPath = $derived(`/patches/${node.slug || ''}`);
  let here = $derived(`/join/${token}`);
  let signInHref = $derived(`/login?mode=signin&redirect=${encodeURIComponent(here)}`);
  let signUpHref = $derived(`/login?redirect=${encodeURIComponent(here)}`);
  let members = $derived(node.member_count || 0);

  // The same three sentences the join sheet says (JoinSheet.svelte).
  let listingNote = $derived(
    node.public_member_list === 'everyone'
      ? "On your profile and on this patch's public member list."
      : node.public_member_list === 'admins'
        ? 'On your profile. This patch publishes only its admins.'
        : node.public_member_list === 'nobody'
          ? 'On your profile. This patch does not publish its member list.'
          : 'On your profile.'
  );

  async function join() {
    if (joining) return;
    joining = true;
    joinError = '';
    try {
      const res = await api(`patch-invites/${token}/accept`, { method: 'POST', body: { visible: listed } });
      await loadMemberships();
      if (!res.already_member) showToast(`You joined ${node.name}`, 'success');
      navigate(`/patches/${res.slug || node.slug}`);
    } catch (e) {
      if (e.status === 404) gone = true;
      else joinError = e.message || 'Could not join';
    } finally {
      joining = false;
    }
  }

  function go(href) {
    return (e) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(href);
    };
  }
</script>

<div class="invite-page">
  {#if loading || !isAuthChecked()}
    <Skeleton lines={5} />
  {:else if gone}
    <div class="invite-block">
      <h1>This invite link no longer works</h1>
      <p class="lt-muted">It has ended, been turned off, or already been used. Ask whoever sent it for a new one.</p>
      <a class="lt-btn lt-btn-secondary" href="/" onclick={go('/')}>Go to {instanceName}</a>
    </div>
  {:else if failed}
    <div class="invite-block">
      <h1>This didn't load</h1>
      <button class="lt-btn lt-btn-secondary" onclick={() => load(token)}>Try again</button>
    </div>
  {:else}
    <div class="invite-block">
      <h1>You're invited to join {node.name}</h1>
      <p>
        {#if invite.invited_by}{invite.invited_by} invited you.{' '}{/if}{node.name} is a patch on {instanceName} with {members === 1 ? '1 member' : `${members} members`}.
      </p>

      {#if node.moved_to}
        <MovedNotice url={node.moved_to} />
      {:else if invite.viewer_standing === 'member'}
        <p class="lt-muted">You're already a member.</p>
        <a class="lt-btn lt-btn-primary" href={patchPath} onclick={go(patchPath)}>Go to {node.name}</a>
      {:else if invite.viewer_standing === 'banned'}
        <p class="lt-muted">You're banned from this patch, so this link can't be used with your account.</p>
      {:else if isLoggedIn()}
        <label class="listing-choice">
          <input type="checkbox" bind:checked={listed} disabled={joining} />
          <span>
            <span class="listing-title">List me publicly as a member</span>
            <span class="lt-muted listing-note">{listingNote} Its admins and members see you either way.</span>
          </span>
        </label>
        {#if joinError}
          <p class="lt-error-text">{joinError}</p>
        {/if}
        <div class="invite-actions">
          <button class="lt-btn lt-btn-primary" onclick={join} disabled={joining}>Join {node.name}</button>
          <a class="lt-btn lt-btn-ghost" href="/" onclick={go('/')}>Not now</a>
        </div>
        <p class="lt-muted invite-aside">Nothing happens unless you press Join.</p>
      {:else if inviteOnly}
        <p class="lt-muted">
          Sign in to join. New accounts on {instanceName} are by invitation, and this link doesn't make one.
        </p>
        <div class="invite-actions">
          <a class="lt-btn lt-btn-primary" href={signInHref} onclick={go(signInHref)}>Sign in</a>
        </div>
      {:else}
        <p class="lt-muted">Sign in or make an account first. You'll come back here to join.</p>
        <div class="invite-actions">
          <a class="lt-btn lt-btn-primary" href={signUpHref} onclick={go(signUpHref)}>Create an account</a>
          <a class="lt-btn lt-btn-secondary" href={signInHref} onclick={go(signInHref)}>Sign in</a>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .invite-page {
    padding-top: 3rem;
    padding-bottom: 3rem;
  }

  .invite-block {
    max-width: 34rem;
    margin: 0 auto;
  }

  .invite-block h1 {
    margin: 0 0 0.75rem;
  }

  .invite-block p {
    line-height: 1.55;
  }

  .listing-choice {
    display: flex;
    gap: 0.6rem;
    align-items: flex-start;
    margin: 1rem 0;
    padding: 0.85rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
  }

  .listing-choice input {
    margin-top: 0.2rem;
  }

  .listing-title {
    display: block;
    font-weight: 600;
  }

  .listing-note {
    display: block;
    font-size: 0.85rem;
  }

  .invite-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.75rem;
  }

  .invite-aside {
    margin-top: 1rem;
    font-size: 0.85rem;
  }
</style>
