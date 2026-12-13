<script>
  /**
   * The patch profile's head (CONTEXT.md "Patch profile", "Docked profile",
   * docs/adr/094): cover, name, counts, the state a patch wears, and the
   * relationship row. One side of the seam the profile already had —
   * header then glimpses — which is what lets a docked profile rest at its
   * head and pull up to the whole thing.
   *
   * Three containers mount this: the page, the panel in the cards pane's
   * slot, and the sheet at the foot of a phone. It is the same rendering in
   * all three, because a patch has one face and it cannot drift.
   *
   * `seed` is a quilt row (`nodes/tree`) from a surface that already has
   * one, and it exists to paint the first frame — a tap on a tile must not
   * wait on a request. The contract is that a seed may only fill in what
   * the surface already knows: everything below reads a seeded field only
   * where `TreeNode` carries it. `PatchRelationship` is safe to hand the
   * seed directly because its three reads — name, moved_to,
   * membership_policy — are all tree-carried (the last one added for this,
   * docs/adr/094 decision 8). What the tree cannot know waits for the
   * payload and renders nothing until it lands: the ban that suppresses a
   * rung, an open claim, and the upcoming-event count, which must never be
   * substituted with the all-time one the tree carries (CONTEXT.md
   * "Upcoming events" — the two are never labelled with each other's word).
   */
  import { api } from '../lib/api.js';
  import { patchLoadError, archivedPatchName } from '../lib/patchError.js';
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import PatchCover from './PatchCover.svelte';
  import PatchDesign from './PatchDesign.svelte';
  import PatchRelationship from './PatchRelationship.svelte';
  import PatchOverflow from './PatchOverflow.svelte';
  import MovedNotice from './MovedNotice.svelte';
  import { getPendingMembershipSlugs, getInvitedMembershipSlugs, getMembershipRoles, loadMemberships } from '../stores/memberships.svelte.js';
  import { GearSix } from 'phosphor-svelte';
  import { identityColorForPatch } from '../lib/quiltTheme.js';
  import MadeWithAI from './MadeWithAI.svelte';
  import TellTheOwner from './TellTheOwner.svelte';
  import { getOutreachEnabled, resetFilters, setSelectedTags } from '../stores/quilt.svelte.js';

  // `layout` is the container's word about the room, never about the patch:
  // 'docked' is a box the profile fills — the sheet at the foot of a phone,
  // the card in the cards pane's slot — where the cover bleeds to the box's
  // own edges, the text sits left, and the relationship row's controls fill
  // the width. Same cover, same name, same row — a patch has one face —
  // laid out for a box narrower than a page. 'sheet' is the docked layout
  // at the foot of a phone, which rests at one fixed height: there the
  // relationship row is laid directly under the cover, ahead of the
  // description, so the primary action is on screen at rest however much a
  // patch wrote about itself.
  // `onToQuilt` is how the container gets the reader back to the quilt
  // after a tag sets its filter: a docked profile is already over the
  // quilt (or the map) and leaves by closing, keeping the reader's scope
  // and surface; the page has no surface behind it, so it navigates.
  let { slug = '', seed = null, onLoaded = () => {}, onStanding = () => {}, layout = 'page', onToQuilt = null } = $props();

  // The payload half. Held in one object rather than eight flags so that
  // "has the truth arrived" is one question, which is what every derived
  // below asks before preferring a seeded answer.
  let loaded = $state(null);
  let error = $state('');
  let archivedName = $state('');
  // Whether the load failed, held apart from the message: a plain
  // not-found has no message, and an empty string is falsy, which left the
  // page stuck on its skeleton.
  let loadFailed = $state(false);
  let hasOpenClaim = $state(false);
  // "Know whose it is? Send them a link" (docs/adr/2026-12-05-anyone-can-
  // tell-the-owner.md). Rides on the outreach switch; not offered to
  // someone whose own claim is in progress, who has said whose it is.
  let tellOwnerOpen = $state(false);
  // The patch's whole design, opened by the cover or the overflow.
  let designOpen = $state(false);
  let outreachOn = $derived(getOutreachEnabled());

  let node = $derived(loaded?.node ?? seed);
  // A seed is enough to draw, so only a head with neither is loading.
  let loading = $derived(!node && !loadFailed);

  let isUnclaimed = $derived(loaded ? loaded.isUnclaimed : !!seed?.is_unclaimed);
  // Credit for the person who put an unclaimed patch on the quilt
  // (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md). Shown
  // only while nobody runs it: once it is claimed the page is the owner's.
  let addedBy = $derived(isUnclaimed ? loaded?.addedBy ?? null : null);
  // Claims on this listing waiting on a reviewer; sent to instance admins only.
  let pendingClaims = $derived(isUnclaimed ? loaded?.pendingClaims ?? 0 : 0);
  // The tree carries the badge as a boolean; the payload as a status
  // string. Same fact, and 'diverged' is the only value that draws it.
  let liningStatus = $derived(loaded ? loaded.liningStatus : (seed?.amended_lining ? 'diverged' : ''));
  // Standing from the store until the payload lands — it already refuses to
  // report a pending request as a role (docs/adr/088). An instance admin
  // holds no membership, so their Settings door arrives with the payload.
  let storeRole = $derived(getMembershipRoles().get(slug) || '');
  let membershipRole = $derived(loaded ? loaded.membershipRole : storeRole);
  let isAdmin = $derived(loaded ? loaded.isAdmin : storeRole === 'admin');
  // Whether the trusted-contributor grant already reaches this viewer here.
  // Only the payload knows, so it is false until the patch has loaded.
  let viewerTrusted = $derived(loaded?.viewerTrusted === true);
  // Only the payload knows a viewer is banned from this patch: me/nodes
  // sends active and pending rows, never banned ones. So the relationship
  // row is right for everyone else on the first frame, and right for a
  // banned viewer a moment later.
  let isBanned = $derived(loaded ? loaded.isBanned : false);
  let hasStanding = $derived(['follower', 'member', 'admin'].includes(membershipRole));
  let requestPending = $derived(getPendingMembershipSlugs().has(slug));
  // An unanswered invitation (docs/adr/098): like a request, it lives in
  // the viewer's own store and never in the node payload, which reports
  // standing only for an active row.
  let invited = $derived(getInvitedMembershipSlugs().has(slug));

  // The same standing in the quilt tree's words (viewer_standing), reported
  // once the payload has landed so a surface holding this patch's row can
  // keep its chip in step with a follow or a request made here.
  let viewerStanding = $derived(
    !loaded || isBanned ? '' : (hasStanding ? membershipRole : requestPending ? 'pending' : invited ? 'invited' : ''),
  );
  $effect(() => {
    if (loaded) onStanding(slug, viewerStanding);
  });

  $effect(() => {
    if (slug) loadNode();
  });

  // Reactive on auth: on a fresh load the session check may still be in
  // flight when the node arrives, so gating this inside load() would race
  // and miss the open claim.
  $effect(() => {
    hasOpenClaim = false;
    if (slug && isUnclaimed && isLoggedIn()) loadClaimState();
  });

  async function loadClaimState() {
    try {
      const data = await api(`nodes/${slug}/claims/mine`);
      hasOpenClaim = !!data.claim;
    } catch {
      // Non-fatal — the claim page itself is the source of truth.
    }
  }

  async function loadNode() {
    error = '';
    loadFailed = false;
    try {
      const data = await api(`nodes/${slug}`);
      loaded = {
        node: data.node || data,
        isMember: data.is_member || false,
        isAdmin: data.is_admin || false,
        membershipRole: data.membership_role || '',
        isUnclaimed: data.is_unclaimed || false,
        addedBy: data.added_by || null,
        pendingClaims: data.pending_claims || 0,
        viewerTrusted: data.viewer_trusted === true,
        liningStatus: data.lining_status || '',
        isBanned: data.is_banned || false,
        followerPermissions: (data.node || data).follower_permissions || null,
      };
      // The glimpses need the standing facts this fetch carries, and one
      // fetch is the point: they take them as props rather than asking
      // again (docs/adr/094 decision 9).
      onLoaded(loaded);
    } catch (e) {
      error = patchLoadError(e);
      archivedName = archivedPatchName(e);
      loadFailed = true;
      loaded = null;
    }
  }

  // Joining or following changes two things the head reads: the node
  // payload's membership_role, and the memberships store a pending request
  // lives in. Refresh both, or asking to join leaves the row offering to
  // join again until the next full load.
  async function reloadStanding() {
    await Promise.all([loadNode(), loadMemberships()]);
  }

  function go(path) {
    return (e) => { e.preventDefault(); navigate(path); };
  }

  // Whether the members figure may be a link: whether the roster would
  // show this viewer anybody, asked the way PatchMembers asks it. Insiders
  // read the whole list; a follower is refused it outright where the
  // patch's follower permissions hide members; anyone else reads what
  // `public_member_list` publishes, and `nobody` publishes no one
  // (docs/adr/095). Only the payload carries the setting, so the figure is
  // plain text on a seeded first frame and becomes a link when the truth
  // lands. A patch with no members has no roster to open.
  let membersListOpen = $derived.by(() => {
    if (!loaded || !(node?.member_count > 0)) return false;
    const role = loaded.membershipRole;
    if (loaded.isAdmin || role === 'member' || role === 'admin') return true;
    if (role === 'follower' && loaded.followerPermissions?.members === false) return false;
    return (loaded.node.public_member_list || 'nobody') !== 'nobody';
  });

  // Thousands separated, never abbreviated: at a community's scale the
  // difference between 1,204 and 1,249 is people somebody knows.
  const countFormat = new Intl.NumberFormat();

  // A tag answers "what else is like this?", so it replaces the filter
  // rather than adding to it: a search or tags left from earlier would
  // narrow the answer to something the reader did not ask.
  function filterQuiltBy(tag) {
    return (e) => {
      e.preventDefault();
      resetFilters();
      setSelectedTags([tag]);
      if (onToQuilt) onToQuilt();
      else navigate('/');
    };
  }
</script>

<!-- One figure of the stat row: the number above its word, a link only
     when there is somewhere this viewer can go. -->
{#snippet stat(n, one, many, href)}
  {#if href}
    <a class="stat stat-link" {href} onclick={go(href)}>
      <span class="stat-n">{countFormat.format(n)}</span>
      <span class="stat-label">{n === 1 ? one : many}</span>
    </a>
  {:else}
    <span class="stat">
      <span class="stat-n">{countFormat.format(n)}</span>
      <span class="stat-label">{n === 1 ? one : many}</span>
    </span>
  {/if}
{/snippet}

{#if loading}
  <div class="profile-loading">
    <div class="skel" style="height: 150px;"></div>
    <div class="skel" style="width: 300px; height: 14px; margin: 12px auto 0;"></div>
  </div>
{:else if loadFailed}
  <div class="profile-error">
    <h2>{archivedName ? `${archivedName} is archived` : 'Patch not found'}</h2>
    {#if error}<p class="lt-muted">{error}</p>{/if}
    <a href="/" class="lt-btn lt-btn-secondary" onclick={go('/')}>Back to Quilt</a>
  </div>
{:else if node}
  <div class="profile-head" class:docked={layout !== 'page'} class:sheet={layout === 'sheet'}>
  <!-- Header: the patch's own block as a cover, name and stats sitting in it -->
  <div class="profile-header">
    <div class="profile-cover" style="background: {identityColorForPatch(node)}">
      <!-- The fabric is clipped to the band's corners here, not on the band
           itself: the overflow menu in the corner opens below the band, and
           a clip on the band cut it off at the cover's foot. -->
      <div class="cover-fabric">
        <PatchCover patch={node} />
        <div class="cover-scrim"></div>
      </div>
      <!-- The cover opens the whole design: the band shows a strip of the
           block under a scrim and a name. Not on the sheet, where a tap on
           the cover pulls the sheet up and a button here would take that
           tap from the largest thing on it; the overflow's entry is the
           way in there. The name and counts let the press through. -->
      {#if layout !== 'sheet'}
        <button
          type="button"
          class="cover-open"
          aria-label="View design"
          title="View design"
          onclick={() => { designOpen = true; }}
        ></button>
      {/if}
      <div class="cover-text">
        <h1 class="profile-name">{node.name}</h1>
        <!-- The stat row: followers, members, upcoming events, the number
             above its word. Every figure is a server total. The events one
             used to be recentEvents.length — a capped page of rows reported
             as a count, so a venue with forty shows advertised five
             (CONTEXT.md "Upcoming events").

             Followers lead and are always shown, because a band with three
             members and four hundred followers is a band, and the head used
             to state only the three. The two are never summed (CONTEXT.md
             "Member count", "Follower count"). An unclaimed patch has no
             members stat: nobody can be a member of a patch nobody runs,
             so its zero would be structure dressed as a small community.

             A figure is a link only where the viewer can open what it
             leads to. Followers lead nowhere: there is no public list of
             who follows a patch. Members lead to the roster only for a
             viewer it will show somebody to (docs/adr/095). Upcoming
             events lead to the calendar, which everyone can read.

             The people figures are on the quilt row, so a seeded head
             states them on the first frame. The upcoming one may not be,
             and the all-time `event_count` beside it on that row must not
             stand in for it, so its slot holds a placeholder until the
             payload lands rather than arriving wrong and correcting
             itself. -->
        <ul class="profile-stats">
          <li>{@render stat(node.follower_count || 0, 'follower', 'followers', '')}</li>
          {#if !isUnclaimed}
            <li>{@render stat(node.member_count || 0, 'member', 'members', membersListOpen ? `/patches/${slug}/members` : '')}</li>
          {/if}
          {#if node.upcoming_event_count !== undefined}
            <li>{@render stat(node.upcoming_event_count, 'upcoming event', 'upcoming events', `/patches/${slug}/events`)}</li>
          {:else}
            <li aria-hidden="true">
              <span class="stat"><span class="stat-n stat-pending"></span><span class="stat-label">upcoming events</span></span>
            </li>
          {/if}
        </ul>
      </div>
      <div class="cover-actions">
        <!-- The room that has no glimpse. Every other workspace surface is
             entered through the section that previews it, but there is
             nothing about a patch's own settings to preview, so the people
             who run the patch would otherwise have to leave the page to
             get at it. `Settings` names a room, which is the test a door
             on this page has to pass (docs/adr/042). -->
        {#if isAdmin}
          <a
            class="cover-settings"
            href="/patches/{slug}/settings"
            onclick={go(`/patches/${slug}/settings`)}
          >
            <GearSix size={15} weight="duotone" />
            <span>Settings</span>
          </a>
        {/if}
        <PatchOverflow {slug} {node} {isAdmin} {isUnclaimed} {hasStanding} onViewDesign={() => { designOpen = true; }} />
      </div>
    </div>
    <PatchDesign open={designOpen} onClose={() => { designOpen = false; }} {node} {slug} {isAdmin} />

    <!-- Where this patch went, said at the top (docs/adr/090). Above the
         description because a reader who has landed on a patch the
         community has left needs the forwarding address before they need
         the blurb, and above the relationship row because joining is the
         thing this banner is answering. -->
    {#if node.moved_to}
      <MovedNotice url={node.moved_to} subject="patch" />
    {/if}

    {#if node.description}
      <p class="profile-desc">{node.description}</p>
      {#if node.ai_use === 'generated'}
        <p class="ai-row"><MadeWithAI value={node.ai_use} /></p>
      {/if}
    {/if}

    <!-- Tags, in the admins' order (docs/adr/021). Each one filters the
         quilt, which is the one surface that already answers "patches
         tagged this". Approved tags only: a suggested one travels as
         pending_tags and is never drawn here (docs/adr/114). Seeded from
         the tree, which carries them, so they are right on the first
         frame. -->
    {#if node.tags?.length}
      <ul class="tag-row" aria-label="Tags">
        {#each node.tags as tag (tag)}
          <li>
            <a
              class="profile-tag"
              href="/"
              title="Show patches tagged {tag} on the quilt"
              onclick={filterQuiltBy(tag)}
            >{tag}</a>
          </li>
        {/each}
      </ul>
    {/if}

    <!-- Nonprofit (#448): self-declared, so the title says who declared it.
         Seeded from the tree, which carries the flag, so it is right on the
         first frame. -->
    {#if node.nonprofit}
      <p class="nonprofit-row">
        <span
          class="lt-pill"
          title={isUnclaimed
            ? 'Whoever added this listing says it is a nonprofit organisation.'
            : "This patch's admins say it is a nonprofit organisation."}
        >Nonprofit</span>
      </p>
    {/if}

    <!-- AI work (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
         decision 6): declared by the patch's admins. The tree carries it
         only when declared, so the seed draws it on the first frame. The
         quilt draws no mark for it; only the page and cards do. -->
    {#if node.ai_work === true}
      <p class="ai-row">
        <span
          class="lt-pill"
          title="This patch's admins say its work relies heavily on AI."
        >AI work</span>
      </p>
    {/if}

    <!-- State is worn in the header, never disguised as an action. The
         unclaimed fact used to be visible only as a blue button, so the
         act shouted while the fact stayed silent (docs/adr/042).
         Provenance is the half this page cannot show on its own: "no one
         runs this" says nobody is in charge, not that the community put
         the listing here, so a visitor meeting it cold reads the page as
         the group's own and the quilt as vouching for it. The clause
         links to About ("Where patches come from") because a signed-in
         visitor has no other standing path there. -->
    {#if isUnclaimed}
      <!-- Two lines, because the one line was doing two jobs: what state
           the patch is in, then what a reader can do about it. The state
           line is the one word the corner mark already uses, then who
           submitted it: the person where they asked to be named
           (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md),
           the community otherwise. The word is the way to About. -->
      <p class="state-notice">
        <a href="/about" class="provenance-link" onclick={go('/about')}>Unclaimed</a>.
        {#if addedBy}
          Submitted by <a href="/users/{addedBy.username}" onclick={go(`/users/${addedBy.username}`)}>{addedBy.display_name || addedBy.username}</a>.
        {:else}
          Submitted by the community.
        {/if}
      </p>
      <p class="state-actions">
        {#if hasOpenClaim}
          <a class="lt-btn lt-btn-secondary lt-btn-sm" href="/patches/{slug}/claim" onclick={go(`/patches/${slug}/claim`)}>Your claim is in progress</a>
        {:else}
          <a class="lt-btn lt-btn-secondary lt-btn-sm" href="/patches/{slug}/claim" onclick={go(`/patches/${slug}/claim`)}>It's mine</a>
        {/if}
        <!-- An instance admin can run a place too, so they are offered the
             claim like anyone, and the queue only when this patch has a
             claim waiting in it. -->
        {#if isAdmin && pendingClaims > 0}
          <a class="lt-btn lt-btn-secondary lt-btn-sm" href="/admin/review/claims" onclick={go('/admin/review/claims')}>Review claims</a>
        {/if}
        {#if outreachOn && !hasOpenClaim}
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { tellOwnerOpen = true; }}>I know whose it is</button>
        {/if}
        <!-- The third thing a visitor to an unclaimed patch may be: neither
             its owner nor somebody who knows them, but the person who keeps
             putting its events up. Leads to the trust ask
             (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
             decision 11). Not offered to somebody the grant already reaches,
             or to an instance admin, who posts here without it. -->
        {#if !isAdmin && !viewerTrusted}
          <a class="lt-btn lt-btn-secondary lt-btn-sm" href="/patches/{slug}/contribute" onclick={go(`/patches/${slug}/contribute`)}>I post its events</a>
        {/if}
      </p>
      {#if outreachOn && !hasOpenClaim}
        <TellTheOwner
          open={tellOwnerOpen}
          onClose={() => { tellOwnerOpen = false; }}
          {slug}
          patchName={node?.name || ''}
        />
      {/if}
    {/if}

    {#if !isUnclaimed && liningStatus === 'diverged'}
      <!-- Public by design (docs/adr/037): this patch amended the shared
           baseline, and the divergence is worn, not whispered. -->
      <p class="amended-lining-row">
        <a
          href="/patches/{slug}/governance"
          class="amended-lining-badge"
          title="This patch changed the shared community standards every patch starts with. Read its version in Governance."
          onclick={go(`/patches/${slug}/governance`)}
        >Amended lining</a>
      </p>
    {/if}
  </div>

  <!-- The relationship row: standing, and the next rung. Nothing else. -->
  <div class="profile-actions">
    <PatchRelationship
      {slug}
      {node}
      {isUnclaimed}
      {isBanned}
      {membershipRole}
      {requestPending}
      {invited}
      {liningStatus}
      onChanged={reloadStanding}
    />
  </div>
  </div>
{/if}

<style>
  .profile-loading {
    padding: 3rem 0;
  }

  .skel {
    background: var(--color-overlay);
    border-radius: 4px;
  }

  .profile-error {
    text-align: center;
    padding: 3rem 0;
  }

  .profile-error h2 {
    margin-bottom: 0.5rem;
  }

  /* Header */
  .profile-header {
    text-align: center;
    margin-bottom: 1.5rem;
  }

  /* Cover: a wide band of the patch's own block. Kept short — the block is
     square, so a tall band would eat the fold before any content shows. */
  .profile-cover {
    position: relative;
    /* min-height, not height: a long name on a narrow screen wraps, and the
       band grows with it rather than clipping the title it exists to show. */
    min-height: 150px;
    border-radius: var(--radius);
    margin-bottom: 0.75rem;
    display: flex;
    align-items: flex-end;
    justify-content: center;
  }

  /* Never overflow: hidden on .profile-cover: the corner's menu (a
     PatchOverflow) hangs below the band and would be cut off with it. */
  .cover-fabric {
    position: absolute;
    inset: 0;
    border-radius: inherit;
    overflow: hidden;
  }

  .cover-scrim {
    position: absolute;
    inset: 0;
    background: linear-gradient(to top, rgba(0, 0, 0, 0.75) 0%, rgba(0, 0, 0, 0.3) 55%, rgba(0, 0, 0, 0) 100%);
  }

  .cover-text {
    position: relative;
    padding: 0.75rem 1rem;
    width: 100%;
  }

  /* The whole band is the press. Under the name in paint order, so the
     name stays readable text; the name's box lets the press through. */
  .cover-open {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    padding: 0;
    background: none;
    border: none;
    border-radius: inherit;
    cursor: zoom-in;
  }

  .cover-open:focus-visible {
    outline: 2px solid var(--color-on-fabric);
    outline-offset: -4px;
  }

  .profile-head:not(.sheet) .cover-text {
    pointer-events: none;
  }

  /* The header's acts ride the cover's top-right corner: present, never
     competing with the name. */
  .cover-actions {
    position: absolute;
    top: 6px;
    right: 6px;
    z-index: 2;
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }

  /* Colored on the trigger itself, never on this container: the overflow
     lives here (docs/adr/042), Svelte renders its modals where they are
     declared, and a color set on the container is inherited by every
     uncolored string inside them. That is how the subscribe modal
     shipped white-on-cream. */
  .cover-actions :global(.overflow-trigger) {
    color: var(--color-on-fabric-muted);
  }

  .cover-actions :global(.overflow-trigger):hover {
    color: var(--color-on-fabric);
    background: var(--color-fabric-scrim-soft);
  }

  /* Carries its own scrim: the corner sits at the pale end of the cover
     gradient, and a bundle can put near-white fabric directly under it.
     The pad is heavier than --color-fabric-scrim-soft and lighter than
     --color-fabric-scrim, tuned by eye for a pill this small; it stays a
     literal rather than bending either token to fit one element. */
  .cover-settings {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.25rem 0.55rem;
    font-size: 0.8rem;
    font-weight: 600;
    line-height: 1.4;
    color: var(--color-on-fabric);
    background: rgba(0, 0, 0, 0.45);
    border-radius: var(--radius);
    text-decoration: none;
    white-space: nowrap;
    transition: background 150ms ease;
  }

  .cover-settings:hover {
    background: rgba(0, 0, 0, 0.65);
    text-decoration: none;
  }

  .profile-name {
    font-size: 1.75rem;
    font-weight: 700;
    margin-bottom: 0.1rem;
    color: var(--color-on-fabric);
    /* Two layers: a tight halo that survives a near-white fabric, plus a
       softer lift. The scrim carries most of the contrast, but a pale
       bundle leaves the top of a wrapped title with little else. */
    text-shadow: 0 0 4px rgba(0, 0, 0, 0.55), 0 1px 3px rgba(0, 0, 0, 0.5);
    overflow-wrap: anywhere;
  }

  .profile-stats {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.35rem 1.4rem;
    list-style: none;
    margin: 0.35rem 0 0;
    padding: 0;
    text-shadow: 0 0 4px rgba(0, 0, 0, 0.55), 0 1px 3px rgba(0, 0, 0, 0.5);
  }

  .stat {
    display: inline-flex;
    flex-direction: column;
    align-items: center;
    line-height: 1.15;
    color: var(--color-on-fabric);
    text-decoration: none;
  }

  .stat-n {
    font-size: 1.1rem;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }

  .stat-label {
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--color-on-fabric-muted);
  }

  /* Waiting on the payload: a bar the height of a figure, so the row is
     the same size before and after and nothing moves when it lands. */
  .stat-pending {
    display: inline-block;
    width: 1.1rem;
    height: 1.1rem;
    margin: 0.05rem 0 0.1rem;
    border-radius: 3px;
    background: var(--color-fabric-scrim-soft);
  }

  /* The cover's text lets presses through to "View design"; a figure that
     leads somewhere takes its own. */
  .stat-link {
    pointer-events: auto;
    border-radius: 4px;
  }

  /* Underlined at rest, not only on hover: on a phone there is no hover,
     and a plain figure beside a tappable one has to look different before
     anyone presses it. */
  .stat-link .stat-label {
    text-decoration: underline;
    text-decoration-color: var(--color-on-fabric-muted);
    text-underline-offset: 2px;
  }

  .stat-link:hover {
    text-decoration: none;
  }

  .stat-link:hover .stat-label,
  .stat-link:focus-visible .stat-label {
    color: var(--color-on-fabric);
    text-decoration-color: var(--color-on-fabric);
  }

  .stat-link:focus-visible {
    outline: 2px solid var(--color-on-fabric);
    outline-offset: 2px;
  }

  @media (max-width: 640px) {
    .profile-cover {
      min-height: 120px;
    }

    .profile-name {
      font-size: 1.4rem;
    }
  }

  .profile-desc {
    font-size: 0.9rem;
    color: var(--color-text-muted);
    line-height: 1.6;
    max-width: 440px;
    margin: 0 auto;
  }

  /* State notice: a line, not a box. "Interruption" is a closed category
     for things loud on purpose (docs/adr/038); unclaimed is a state. */
  .state-notice {
    font-size: 0.85rem;
    color: var(--color-text-muted);
    margin-top: 0.6rem;
  }

  /* The provenance clause reads at the weight of the state it explains, so
     the claim link stays the only bright thing on the line — a fact styled
     like an act is the confusion docs/adr/042 removed from this header. */
  .state-notice .provenance-link {
    color: inherit;
    text-decoration: underline;
  }

  .state-notice .provenance-link:hover {
    color: var(--color-text);
  }

  /* What a reader can do about the state, kept off the line that states
     it. Outlined, because a ghost button here drew as bare text and read as
     a third sentence; small, so neither outweighs Follow below. */
  .state-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }

  .amended-lining-row,
  .nonprofit-row,
  .ai-row {
    text-align: center;
    margin-top: 0.5rem;
  }

  .tag-row {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.35rem;
    list-style: none;
    padding: 0;
    margin: 0.6rem 0 0;
  }

  .profile-tag {
    display: inline-block;
    padding: 0.1rem 0.55rem;
    font-size: 0.78rem;
    line-height: 1.5;
    color: var(--color-text-muted);
    border: 1px solid var(--color-border);
    border-radius: 999px;
    text-decoration: none;
    transition: color 150ms ease, border-color 150ms ease;
  }

  .profile-tag:hover,
  .profile-tag:focus-visible {
    color: var(--color-text);
    border-color: var(--color-text-muted);
    text-decoration: none;
  }

  .amended-lining-badge {
    display: inline-block;
    font-size: 0.7rem;
    letter-spacing: 0.03em;
    text-transform: uppercase;
    padding: 0.15rem 0.5rem;
    border-radius: 999px;
    border: 1px solid var(--color-warning, #b5892e);
    color: var(--color-warning, #b5892e);
    text-decoration: none;
  }

  .amended-lining-badge:hover {
    background: color-mix(in srgb, var(--color-warning, #b5892e) 10%, transparent);
  }

  /* The relationship row */
  /* No bottom margin: the head ends where its container says it does — a
     page and a panel have glimpses under it, a sheet at rest has the edge
     of the screen. The container owns the gap (docs/adr/094). */
  .profile-actions {
    display: flex;
    justify-content: center;
  }

  /* ---- The docked layout: a box the profile fills (docs/adr/094) ------ */
  /* The cover reaches the box's own edges and top corners — the box clips
     it — by cancelling the gutter the dock's scroll box keeps for the text
     below. The retired docked card did this and it was the thing worth
     keeping from it: a band of fabric edge to edge reads as the patch
     itself, where a rounded thumbnail inside a margin reads as a card about
     it. */
  .profile-head.docked .profile-cover {
    margin: 0 calc(-1 * var(--pw-gutter)) 0.75rem;
    border-radius: 0;
    min-height: 132px;
  }

  .profile-head.docked .cover-text {
    padding: 0.75rem var(--pw-gutter);
  }

  .profile-head.docked .profile-stats {
    justify-content: flex-start;
  }

  .profile-head.docked .stat {
    align-items: flex-start;
  }

  /* The dismiss rides the cover's top-left corner; on a sheet the handle its
     top centre. The name starts below both, and text reads left the way the
     card's did — centred copy in a narrow box puts every line's start
     somewhere else. */
  .profile-head.docked .profile-header,
  .profile-head.docked .amended-lining-row,
  .profile-head.docked .ai-row {
    text-align: left;
  }

  .profile-head.docked .profile-desc {
    margin: 0;
    max-width: none;
  }

  .profile-head.docked .tag-row {
    justify-content: flex-start;
  }

  /* The relationship row fills the width: one or two controls a thumb can
     land on rather than a small pair centred under the blurb. The tap
     height is a phone's; in the pane's card it is simply generous. */
  .profile-head.docked .profile-actions {
    justify-content: stretch;
    margin-top: 0.75rem;
  }

  .profile-head.docked .profile-actions :global(.relationship-row) {
    flex: 1;
  }

  .profile-head.docked .profile-actions :global(.relationship-row > *) {
    flex: 1;
    min-width: 0;
  }

  .profile-head.docked .profile-actions :global(.standing),
  .profile-head.docked .profile-actions :global(.lt-btn) {
    width: 100%;
    justify-content: center;
    min-height: 44px;
    font-size: 0.9rem;
  }

  /* ---- The sheet: the docked layout at one resting height -------------- */
  /* The row moves up under the cover, in paint order only. The header's box
     dissolves so its children and the row are siblings of one column, and
     `order` lifts the cover (and a moved notice, which answers the row and
     so stays above it) and then the row ahead of the rest. The source
     order, which a screen reader and the Tab key follow, is unchanged. */
  .profile-head.sheet {
    display: flex;
    flex-direction: column;
  }

  .profile-head.sheet .profile-header {
    display: contents;
  }

  .profile-head.sheet .profile-cover,
  .profile-head.sheet :global(.moved-notice) {
    order: -2;
  }

  .profile-head.sheet .profile-actions {
    order: -1;
    margin: 0 0 0.9rem;
  }
</style>
