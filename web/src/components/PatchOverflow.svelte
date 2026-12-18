<script>
  /**
   * The patch profile's overflow (docs/adr/042): the acts that are real but
   * rare, kept out of the relationship row and off the glimpses.
   *
   * - Share — the patch's link to hand out, the short one where the quilt
   *   has a short domain, with a QR code
   *   (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). On every
   *   patch for every reader, so the menu is never empty now.
   * - View design — the patch's block whole, which the cover behind the
   *   name shows only as a band. The cover opens it too, except on the
   *   sheet at the foot of a phone, where a tap on the cover pulls the
   *   sheet up; this entry is the way in that every layout has.
   * - Subscribe — the per-patch ICS/RSS feeds, which until now were
   *   reachable only from inside the workspace's Events tab, hiding a
   *   public feature from the public page.
   * - Workspace view — the one place the UI says "workspace" out loud, and
   *   the one door that names a container rather than a room. Redundant by
   *   construction (a glimpse renders whenever its viewer may enter it), so
   *   it is a fallback, not the way in.
   * - View as a visitor — the patch's own admins, checking what they are
   *   publishing. The only way to answer that used to be to sign out
   *   (F-126), and one board member did: "signing out is how I lost my
   *   account this afternoon."
   * - Notifications — a person's own level for this patch (issue #557),
   *   for anyone holding a relationship here, a follower included.
   * - Mute events — a signed-in reader leaves this patch's events out of
   *   the whole-quilt Events list, and Unmute events puts them back
   *   (docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md).
   * - Report — signed-in visitors who don't run the patch.
   * - Why can't I hide this? — last and quieter, for a signed-in reader:
   *   the quilt offers no per-patch hide, and this points to My Quilt. On a
   *   patch that declares AI work or amended the lining the line is "Hide
   *   patches like this" and opens the Discovery switches in Account
   *   settings, since those two kinds can be hidden.
   */
  import { DotsThree } from 'phosphor-svelte';
  import { navigate, getQuery } from '../stores/router.svelte.js';
  import { isLoggedIn, getUser } from '../stores/auth.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { loadMutedPatches, isMutedPatch, mutePatch, unmutePatch } from '../stores/mutedPatches.svelte.js';
  import { scopedPath } from '../lib/scope.js';
  import { getInstanceName } from '../stores/quilt.svelte.js';
  import { signedInForPatchView } from '../lib/preview.js';
  import Modal from './Modal.svelte';
  import { ltMenu } from '../lib/lt.js';
  import ReportButton from './ReportButton.svelte';
  import SubscribeFeeds from './SubscribeFeeds.svelte';
  import ShareLink from './ShareLink.svelte';
  import PatchNotificationLevel from './PatchNotificationLevel.svelte';
  import { getMembershipRoles } from '../stores/memberships.svelte.js';

  let {
    slug = '',
    node = null,
    isAdmin = false,
    isUnclaimed = false,
    hasStanding = false,
    // Opens the patch's whole design. The head owns the dialog, because
    // its cover opens the same one.
    onViewDesign = null,
    liningStatus = '',
  } = $props();

  // Already previewing: the banner's own control is the way back, and a
  // menu item offering to start again would be a dead end.
  let previewing = $derived(getQuery().get('as') === 'visitor');

  let menuEl = $state(null);
  let subscribeOpen = $state(false);
  let shareOpen = $state(false);
  let reportOpen = $state(false);
  let notifyOpen = $state(false);
  let whyOpen = $state(false);
  let muteBusy = $state(false);

  // Muting is the reader's own Events list, so any signed-in reader, and
  // not in a visitor preview.
  let canMute = $derived(signedInForPatchView(isLoggedIn()) && !!node?.id);
  let muted = $derived(isMutedPatch(node?.id));

  // The two kinds of patch a reader can already hide, by a switch in
  // Account settings: declared AI work, and an amended lining. On those the
  // last line offers the switch; on every other patch it answers why there
  // is none.
  let hideable = $derived(
    node?.ai_work === true || (!isUnclaimed && liningStatus === 'diverged'),
  );

  $effect(() => {
    if (canMute) loadMutedPatches(getUser()?.id);
  });

  async function toggleMute() {
    if (muteBusy || !node?.id) return;
    muteBusy = true;
    try {
      if (muted) {
        await unmutePatch(node.id);
        showToast('Events unmuted', 'success');
      } else {
        await mutePatch({ id: node.id, slug: node.slug || slug, name: node.name });
        showToast('Events muted', 'success');
      }
    } catch (e) {
      showToast(e.message || 'Could not change this', 'error');
    } finally {
      muteBusy = false;
    }
  }

  // Anyone with an active relationship, a follower included: a follower is
  // who most wants to quiet a patch. Not in a visitor preview, which shows
  // what somebody with no relationship sees.
  let canSetLevel = $derived(
    signedInForPatchView(isLoggedIn()) && getMembershipRoles().has(slug),
  );

  // Subscribable feeds exist only for public patches (docs/adr/031).
  let feedAvailable = $derived(node?.visibility === 'public');
  // Unclaimed patches have no governance, so their workspace root is the
  // events calendar (docs/adr/039).
  let workspaceHref = $derived(`/patches/${slug}/${isUnclaimed ? 'events' : 'governance'}`);
  let canEnterWorkspace = $derived(hasStanding || isAdmin);

  // Reporting is a signed-in act, so it is not on the menu a visitor
  // sees, so it is not on the menu a preview shows (F-126).
  let canReport = $derived(signedInForPatchView(isLoggedIn()) && !isAdmin && !!node?.id);

  // Offered to the people who set what this patch publishes. A member can
  // already see roughly what a visitor sees by having no admin surfaces;
  // an admin cannot, and is the one being asked to decide.
  let canPreview = $derived(isAdmin && !previewing);
  let previewHref = $derived(`/patches/${slug}?as=visitor`);

</script>

{#if slug}
  <div class="overflow-container">
    <button
      class="overflow-trigger"
      aria-label="More actions"
      use:ltMenu={{ list: menuEl, align: 'end' }}
      title="More actions"
    >
      <DotsThree size={20} weight="bold" />
    </button>

    <div class="lt-popover lt-menu overflow-menu" bind:this={menuEl}>
        <button class="lt-menu-item" onclick={() => { shareOpen = true; }}>Share</button>
        {#if onViewDesign}
          <button class="lt-menu-item" onclick={() => onViewDesign()}>View design</button>
        {/if}
        {#if feedAvailable}
          <button class="lt-menu-item" onclick={() => { subscribeOpen = true; }}>Subscribe</button>
        {/if}
        {#if canSetLevel}
          <button class="lt-menu-item" onclick={() => { notifyOpen = true; }}>Notifications</button>
        {/if}
        {#if canMute}
          <button class="lt-menu-item" onclick={toggleMute}>{#if muted}Unmute events{:else}Mute events{/if}</button>
        {/if}
        {#if canEnterWorkspace}
          <a
            class="lt-menu-item"
            href={workspaceHref}
            onclick={(e) => { e.preventDefault(); navigate(workspaceHref); }}
          >Workspace view</a>
        {/if}
        {#if canPreview}
          <!-- A real page load, not navigate(): the components that fetch
               this patch key their effects on its slug, which does not
               change when only the query does, so a soft navigation would
               leave half the page holding an admin's answers under a
               visitor's banner. Letting the browser follow the href also
               makes middle-click and open-in-new-tab do the obvious
               thing, which for "show me the visitor view" is worth
               having. -->
          <a class="lt-menu-item" href={previewHref}>View as a visitor</a>
        {/if}
        {#if canReport}
          <button class="lt-menu-item" onclick={() => { reportOpen = true; }}>Report</button>
        {/if}
        {#if canMute}
          <hr class="lt-menu-divider" />
          {#if hideable}
            <a
              class="lt-menu-item why-item"
              href="/settings?show=discovery"
              onclick={(e) => { e.preventDefault(); navigate('/settings?show=discovery'); }}
            >Hide patches like this</a>
          {:else}
            <button class="lt-menu-item why-item" onclick={() => { whyOpen = true; }}>Why can't I hide this?</button>
          {/if}
        {/if}
    </div>
  </div>

  <!-- Mounted outside the menu on purpose: opening the modal closes the
       menu, and a modal rendered inside it would be destroyed with it. -->
  {#if canReport}
    <ReportButton
      entityType="node"
      entityId={node.id}
      entityName={node.name}
      variant="headless"
      bind:open={reportOpen}
    />
  {/if}

  <Modal open={shareOpen} label="Share {node?.name || 'this patch'}" onClose={() => { shareOpen = false; }}>
    {#snippet children()}
      <h2 class="subscribe-title share-title">Share {node?.name || 'this patch'}</h2>
      <ShareLink {slug} patchName={node?.name || ''} />
    {/snippet}
  </Modal>

  <Modal open={notifyOpen} label="Notifications from {node?.name || 'this patch'}" onClose={() => { notifyOpen = false; }}>
    {#snippet children()}
      <h2 class="subscribe-title share-title">Notifications from {node?.name || 'this patch'}</h2>
      {#if notifyOpen}
        <div class="share-title">
          <PatchNotificationLevel {slug} patchName={node?.name || ''} />
        </div>
      {/if}
    {/snippet}
  </Modal>

  <Modal open={whyOpen} label="Why can't I hide this?" onClose={() => { whyOpen = false; }}>
    {#snippet children()}
      <div class="share-title">
        <h2 class="subscribe-title">Why can't I hide this?</h2>
        <p class="why-body">Patchwork only lets you hide self-reported AI content or patches that don't agree to community guidelines from {getInstanceName()}. However, you can curate your own quilt by following the patches you care about.</p>
        <button
          class="lt-btn lt-btn-primary"
          onclick={() => { whyOpen = false; navigate(scopedPath('quilt', 'my')); }}
        >Open My Quilt</button>
      </div>
    {/snippet}
  </Modal>

  <Modal open={subscribeOpen} label="Subscribe to {node?.name || 'this patch'}" onClose={() => { subscribeOpen = false; }}>
    {#snippet children()}
      <h2 class="subscribe-title">Subscribe</h2>
      <SubscribeFeeds {slug} />
    {/snippet}
  </Modal>
{/if}

<style>
  /* Liquid Textile's menu (ltMenu): its list is the popover below. */
  .overflow-container {
    position: relative;
    display: inline-flex;
    --lt-z-menu: 60;
  }

  .overflow-trigger {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    color: var(--color-text-muted);
    background: none;
    border: none;
    border-radius: var(--radius);
    cursor: pointer;
    transition: background 150ms ease, color 150ms ease;
    min-width: var(--lt-target);
    min-height: var(--lt-target);
  }

  .overflow-trigger:hover {
    color: var(--color-text);
    background: var(--color-overlay);
  }

  /* Left, like the sheet under it: the header this menu sits in centres
     its text and a modal declared here inherits that. */
  .share-title {
    text-align: left;
  }

  /* Liquid Textile's menu stops at 320px and scrolls, which on a phone,
     where every row is a full touch target, hid the last line below the
     fold. This menu is a short fixed list, so it takes the room it needs. */
  .overflow-menu {
    max-height: min(80vh, 36rem);
  }

  /* The last line of the menu asks a question rather than acting, so it
     reads quieter than the acts above it. */
  .why-item {
    color: var(--color-text-muted);
    font-size: var(--lt-text-xs);
  }

  .why-body {
    margin-bottom: 1rem;
  }

  .subscribe-title {
    font-size: 1.15rem;
    font-weight: 700;
    margin-bottom: 0.75rem;
    padding-right: 1.5rem;
  }
</style>
