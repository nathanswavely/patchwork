<script>
  /**
   * What spares a suggester the review on an active patch: becoming a
   * member, offered by the patch's own membership policy
   * (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
   * decision 6).
   *
   *   open               → join
   *   approval_required  → ask to join
   *   invite_only        → nothing to offer; the caller says what it can
   *
   * The join itself is the existing one: the same sheet, the same endpoint,
   * the same two toasts as the patch page. Nothing here is a second way in.
   *
   * Like TrustAsk it has two presentations. On the event form it is a line,
   * and the sheet opens over the form so a half-written event is kept. On
   * the patch's own page (`page`) it is the button.
   */
  import { api } from '../lib/api.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import {
    getPendingMembershipSlugs,
    getInvitedMembershipSlugs,
    loadMemberships,
  } from '../stores/memberships.svelte.js';
  import JoinSheet from './JoinSheet.svelte';

  let {
    slug = '',
    patchName = '',
    membershipPolicy = '',
    liningStatus = '',
    page = false,
    // Called after a join or a request lands, once the memberships store
    // has been refreshed, so the caller can re-read its own standing.
    onChanged = () => {},
  } = $props();

  let sheetOpen = $state(false);
  let joining = $state(false);

  let isOpen = $derived(membershipPolicy === 'open');
  let isApproval = $derived(membershipPolicy === 'approval_required');
  let requested = $derived(getPendingMembershipSlugs().has(slug));
  let invited = $derived(getInvitedMembershipSlugs().has(slug));
  let patchHref = $derived(`/patches/${slug}`);

  function openSheet() {
    if (!isLoggedIn()) {
      navigate(`/login?mode=signin&redirect=${encodeURIComponent(`/patches/${slug}/contribute`)}`);
      return;
    }
    sheetOpen = true;
  }

  // `listed` is the sheet's listing choice
  // (docs/adr/2026-12-07-joining-says-where-you-are-listed.md), sent with
  // the join exactly as the patch page sends it, so a membership made from
  // here is never listed against the person's wish.
  async function handleJoin(message, listed = true) {
    joining = true;
    try {
      const result = await api(`nodes/${slug}/join`, {
        method: 'POST',
        body: message ? { message, visible: listed } : { visible: listed },
      });
      await loadMemberships();
      await onChanged();
      showToast(result.status === 'pending' ? 'Membership request sent' : 'You are now a member', 'success');
    } catch (e) {
      showToast(e.message || 'Could not join', 'error');
    } finally {
      joining = false;
      sheetOpen = false;
    }
  }

  function go(path) {
    return (e) => {
      e.preventDefault();
      navigate(path);
    };
  }
</script>

{#if page}
  {#if invited}
    <p>You've been invited to join. Answer on <a href={patchHref} onclick={go(patchHref)}>{patchName}'s page</a>.</p>
  {:else if requested}
    <p>Your request to join is waiting for its admins.</p>
  {:else if isOpen}
    <p>Anyone can join.</p>
    <div class="lt-actions">
      <button type="button" class="lt-btn lt-btn-primary" disabled={joining} onclick={openSheet}>Join {patchName}</button>
      <a class="lt-btn lt-btn-secondary" href={patchHref} onclick={go(patchHref)}>Back</a>
    </div>
  {:else if isApproval}
    <p>Its admins approve new members.</p>
    <div class="lt-actions">
      <button type="button" class="lt-btn lt-btn-primary" disabled={joining} onclick={openSheet}>Ask to join</button>
      <a class="lt-btn lt-btn-secondary" href={patchHref} onclick={go(patchHref)}>Back</a>
    </div>
  {/if}
{:else if invited}
  <p class="lt-muted join-line">
    Members post events directly. You've been invited to join.
    <a href={patchHref} onclick={go(patchHref)}>Answer on the patch's page.</a>
  </p>
{:else if requested}
  <p class="lt-muted join-line">Members post events directly. Your request to join is waiting.</p>
{:else if isOpen || isApproval}
  <p class="lt-muted join-line">
    Members post events directly.
    <button type="button" class="join-btn" disabled={joining} onclick={openSheet}>
      {isOpen ? `Join ${patchName}.` : 'Ask to join.'}
    </button>
  </p>
{/if}

{#if isOpen || isApproval}
  <JoinSheet
    open={sheetOpen}
    onClose={() => { sheetOpen = false; }}
    onConfirm={handleJoin}
    {slug}
    {patchName}
    {membershipPolicy}
    {liningStatus}
    submitting={joining}
  />
{/if}

<style>
  .join-line {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
    margin-top: 0.5rem;
  }

  .join-btn {
    padding: 0;
    border: none;
    background: none;
    font: inherit;
    font-size: inherit;
    color: var(--color-primary);
    cursor: pointer;
    text-decoration: underline;
  }
</style>
