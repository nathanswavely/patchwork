<script>
  /**
   * The home patch offer
   * (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md): one
   * real patch a quilt's stewards chose for a newcomer to join, shown on
   * Welcome (`card`) and on an empty My Quilt (the line). Renders nothing
   * unless the quilt names one *and* this person could take it up — see
   * lib/homePatch.js for the rule.
   *
   * The join is the ordinary one: the same sheet, endpoint and listing
   * choice as the patch page (JoinToPost is the same borrowing). Nobody is
   * joined by arriving here, and the button says what will happen: "Become
   * a member" on an open patch, "Ask to become a member" where its admins
   * approve.
   *
   * It never says "join" and never repeats the quilt's name. The person
   * reading Welcome created an account on this quilt a screen ago, the
   * intro card called that "Join", and a home patch is likely to be named
   * after its quilt: "Join" and a name like the quilt's, under "Welcome to"
   * the quilt, reads as being asked to sign up twice (decision 8).
   * "Become a member" is the join sheet's own title and the patch page's
   * own verb, so the account and the membership keep different words.
   *
   * The words say the patch is for talking about the quilt and never that
   * it runs it. Who runs the quilt is the Label's to say (docs/adr/023),
   * and no patch's vote changes that.
   */
  import { api } from '../lib/api.js';
  import { getUser } from '../stores/auth.svelte.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { getHomePatch } from '../stores/quilt.svelte.js';
  import {
    getMembershipRoles,
    getPendingMembershipSlugs,
    getInvitedMembershipSlugs,
    isMembershipsLoaded,
    loadMemberships,
  } from '../stores/memberships.svelte.js';
  import { homePatchOffer } from '../lib/homePatch.js';
  import JoinSheet from './JoinSheet.svelte';

  let {
    card = false,
    // Called once a join has made a member, before the person is taken to
    // the patch. Welcome dismisses onboarding here, or the zero-membership
    // redirect would pull them back.
    onJoined = () => {},
  } = $props();

  let home = $derived(getHomePatch());
  let user = $derived(getUser());

  // What only the patch's own read says about this viewer: a ban, and the
  // lining state. Null until it answers, and nothing is offered until then,
  // so a banned person never sees the offer flash.
  let node = $state(null);
  $effect(() => {
    const slug = home?.slug;
    node = null;
    if (!slug || !user) return;
    let stale = false;
    api(`nodes/${slug}`).then((data) => { if (!stale) node = data; }).catch(() => {});
    return () => { stale = true; };
  });

  let offer = $derived(
    !user || !node || !isMembershipsLoaded()
      ? null
      : homePatchOffer(home, {
          role: getMembershipRoles().get(home.slug) || '',
          requested: getPendingMembershipSlugs().has(home.slug),
          invited: getInvitedMembershipSlugs().has(home.slug),
          banned: !!node.is_banned,
          liningStatus: node.lining_status || '',
          hidesAmended: !!user.hide_amended_linings,
        })
  );

  // A request sent from here keeps its line on the card: the offer itself
  // goes (the person has asked), and silence would read as nothing happening.
  let asked = $state(false);
  let sheetOpen = $state(false);
  let joining = $state(false);
  let patchHref = $derived(`/patches/${home?.slug || ''}`);

  async function handleJoin(message, listed = true) {
    const slug = home.slug;
    joining = true;
    try {
      const result = await api(`nodes/${slug}/join`, {
        method: 'POST',
        body: message ? { message, visible: listed } : { visible: listed },
      });
      if (result.status === 'pending') {
        asked = true;
        await loadMemberships();
        showToast('Membership request sent', 'success');
      } else {
        await loadMemberships();
        await onJoined();
        showToast('You are now a member', 'success');
        navigate(`/patches/${slug}`);
      }
    } catch (e) {
      showToast(e.message || 'Could not join', 'error');
    } finally {
      joining = false;
      sheetOpen = false;
    }
  }

  function goPatch(e) {
    e.preventDefault();
    navigate(patchHref);
  }
</script>

{#if offer}
  {#if card}
    <div class="home-offer">
      <p class="home-offer-what">
        <a href={patchHref} target="_blank" rel="noopener">{offer.name}</a> is a patch for talking about this quilt itself.
        {offer.kind === 'join' ? 'Anyone can become a member.' : 'Its admins approve new members.'}
      </p>
      <button type="button" class="lt-btn lt-btn-secondary" disabled={joining} onclick={() => (sheetOpen = true)}>
        {offer.kind === 'join' ? 'Become a member' : 'Ask to become a member'}
      </button>
    </div>
  {:else}
    <p class="lt-muted home-offer-line">
      <a href={patchHref} onclick={goPatch}>{offer.name}</a> is a patch for talking about this quilt itself.
      <button type="button" class="home-offer-btn" disabled={joining} onclick={() => (sheetOpen = true)}>
        {offer.kind === 'join' ? 'Become a member.' : 'Ask to become a member.'}
      </button>
    </p>
  {/if}
  <JoinSheet
    open={sheetOpen}
    onClose={() => { sheetOpen = false; }}
    onConfirm={handleJoin}
    slug={offer.slug}
    patchName={offer.name}
    membershipPolicy={offer.policy}
    liningStatus={node?.lining_status || ''}
    submitting={joining}
  />
{:else if asked && home}
  <p class="lt-muted" class:home-offer={card} class:home-offer-line={!card}>
    Request sent. {home.name}'s admins will answer.
  </p>
{/if}

<style>
  .home-offer {
    margin: 0 0 1rem;
    padding: 1rem 1.25rem;
    border: 1px solid var(--color-border);
    border-radius: 8px;
    font-size: 0.9rem;
  }
  .home-offer-what {
    margin: 0 0 0.75rem;
    line-height: 1.5;
  }
  .home-offer-what a,
  .home-offer-line a {
    font-weight: 600;
    color: var(--color-primary);
    text-decoration: none;
  }
  .home-offer-line {
    margin: 1rem auto 0;
    padding: 0 1rem;
    max-width: 34rem;
    text-align: center;
    font-size: 0.88rem;
    line-height: 1.5;
  }
  /* Reads as a link in a sentence and is a button, because it opens a sheet
     and goes nowhere. */
  .home-offer-btn {
    border: none;
    background: none;
    padding: 0;
    font: inherit;
    font-weight: 600;
    color: var(--color-primary);
    cursor: pointer;
  }
  .home-offer-btn:hover {
    text-decoration: underline;
  }
  .home-offer-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }
</style>
