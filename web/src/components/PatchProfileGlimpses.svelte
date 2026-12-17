<script>
  import { locationsOf } from '../lib/patchLocations.js';
  import PatchLocationsList from './PatchLocationsList.svelte';
  /**
   * The patch profile's glimpses (CONTEXT.md "Patch profile", docs/adr/042,
   * docs/adr/094): one section per workspace room, each a preview of the
   * room and itself the way in. The other side of the profile's seam —
   * head, then these.
   *
   * The four fetches live here rather than beside the head's, which is what
   * lets a docked profile defer them: a sheet at rest has a head and no
   * glimpses, and mounting this component is what a pull costs. They used
   * to run from inside the page's own `loadNode`, so there was no way to
   * have the patch without also having its rooms.
   *
   * The standing facts arrive as props from the head's one fetch rather
   * than being asked for again — `wantGovernance` and every `show*` gate
   * below reads them, and a second `nodes/:slug` per profile would be the
   * cost this split exists to avoid.
   */
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import { signedInForPatchView, viewingAsVisitor } from '../lib/preview.js';
  import { getSubmissionsEnabled } from '../stores/quilt.svelte.js';
  import { eventPostingRight } from '../lib/patchWorkspace.js';
  import { handleFromDID } from '../lib/atproto.js';
  import { isDirectRow } from '../lib/proposalRow.js';
  import { senseRowWord } from '../lib/proposalRow.js';
  import { formatEventDate, formatEventTime, upcomingFrom, formatDay } from '../lib/datetime.js';
  import MadeWithAI from './MadeWithAI.svelte';
  import { listAiValue } from '../lib/aiUse.js';
  import EventRowFacts from './EventRowFacts.svelte';
  import { httpHref, linkHost } from '../lib/links.js';
  import PatchGlimpseNotices from './PatchGlimpseNotices.svelte';
  import PatchGlimpseHelp from './PatchGlimpseHelp.svelte';

  // The glimpse shows three, not the five it used to fetch. A stacked row
  // is taller than the clipped one-liner it replaces, and the section
  // heading is now a door (docs/adr/042) — so the fourth and fifth event
  // cost a scroll on a page read at a glance and buy nothing the door
  // doesn't already offer.
  const GLIMPSE_EVENTS = 3;

  let {
    slug = '',
    node = null,
    // Standing as the node payload reports it — true for followers too, which
    // is why every gate below reads `membershipRole` instead. Kept in the
    // bundle the containers hand over.
    isMember = false,
    isAdmin = false,
    isUnclaimed = false,
    // The viewer's trusted-contributor grant reaches this unclaimed patch
    // (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar).
    viewerTrusted = false,
    isBanned = false,
    membershipRole = '',
    // Taken, and deliberately not read for governance. Follower permissions
    // set what a patch's *workspace* offers a follower (docs/adr/050); they
    // never decide what the patch's public face shows, and the containers
    // that mount this pass the whole standing bundle.
    followerPermissions = null,
    // Whether this patch's lining is its own writing. It rides the node
    // payload's *envelope* (`lining_status`), not the node object, so it
    // arrives as a prop from the containers that already unpack it —
    // `node.lining_status` is always undefined and silently dropped the row
    // for a diverged patch too, which is the one case it must not.
    liningStatus = '',
    // Whether to go and ask the rooms. A sheet at rest mounts these so the
    // first section shows under the fold — the cut is what says there is
    // more — but a tap on the quilt must stay one request (docs/adr/094
    // decision 4), so the four fetches wait for the pull. About needs no
    // fetch and renders either way.
    active = true,
  } = $props();

  let recentEvents = $state([]);
  // Whether the rooms have answered. An empty state before they have would
  // report "no events" about a patch nobody has asked yet.
  let loaded = $state(false);
  let members = $state([]);
  let memberTotal = $state(0);
  // What this patch publishes (docs/adr/095), read off the listing that
  // applied it. Without it a follower — an outsider for this purpose — gets
  // the standing clause below, an empty array, and a glimpse announcing
  // "No members yet" about a patch with forty people in it.
  let publicMemberList = $state('everyone');
  let recentProposals = $state([]);
  let proposalTotal = $state(0);
  let votesOwed = $state(0);
  let governanceDocs = $state([]);
  // Whether the governance list this viewer got held only what the patch
  // published. Read off the listing that applied the rule, so the empty
  // state can say which kind of empty it is without counting anything it
  // was not shown.
  let governancePublishedOnly = $state(false);
  // Whether the proposals this viewer got were withheld rather than absent,
  // read off the listing that applied the rule
  // (docs/adr/2026-09-18-the-default-should-match-the-assumption.md). Same
  // reason the roster reads public_member_list: an empty array cannot tell
  // "nothing decided yet" from "not published", and those want opposite copy.
  let recordWithheld = $state(false);

  // Standing is the membership relationship, never instance-admin power:
  // an instance admin can manage any patch without standing in it.
  let hasStanding = $derived(['follower', 'member', 'admin'].includes(membershipRole));

  // Governance is asked about on every claimed patch, for every viewer, and
  // the server decides what comes back: a document published to everyone
  // reaches everyone (docs/adr/036), and proposals are a public read
  // (docs/adr/050). This used to require `followerPermissions.charters` or
  // `.proposals`, which meant the Minimal template's two `false`s hid the
  // whole section from a signed-out visitor — so a patch that had
  // deliberately published its minutes showed a stranger nothing about
  // documents, and the sentence promising "posted here" led nowhere (F-052).
  // Unclaimed patches carry no governance at all (docs/adr/039): absence,
  // not an empty room.
  let canSeeGovernance = $derived(!isUnclaimed);

  // What posting an event here would actually do — see eventPostingRight.
  //
  // Both viewer facts go through the preview (F-126): the server is
  // answering this page as the public, so a reader previewing must not be
  // offered the door a signed-in stranger gets, nor the one an instance
  // admin gets.
  let postingRight = $derived(eventPostingRight({
    signedIn: signedInForPatchView(isLoggedIn()),
    isInstanceAdmin: isInstanceAdmin() && !viewingAsVisitor(),
    viewerTrusted: viewerTrusted === true,
    isUnclaimed,
    // The role test, stated here rather than taken from the isMember prop:
    // it is the same answer since docs/adr/117, and the gate should not
    // depend on which of the two a container happened to hand over.
    isMemberOrAdmin: membershipRole === 'member' || membershipRole === 'admin',
    isBanned,
    submissionsEnabled: getSubmissionsEnabled(),
    acceptSuggestions: node?.accept_event_suggestions === true,
    hasMoved: !!node?.moved_to,
  }));

  /**
   * A glimpse renders when the room has something in it, or when the viewer
   * may act in it, or when they have standing — collapsing only when the
   * room is both empty and inert for them. Without the standing clause a
   * brand-new patch renders zero doors and strands its own admin.
   */
  let showEvents = $derived(recentEvents.length > 0 || hasStanding || isAdmin || postingRight !== 'none');
  // Whoever is not in the room reads the patch's public answer, instance
  // admins excepted — they see every room already, everywhere.
  let rosterInsider = $derived(isAdmin || membershipRole === 'member' || membershipRole === 'admin');
  let rosterWithheld = $derived(!rosterInsider && publicMemberList === 'nobody');
  let rosterAdminsOnly = $derived(!rosterInsider && publicMemberList === 'admins');
  // A withheld list collapses the glimpse rather than showing an empty one:
  // the door it would be is the members page, and that page says why.
  let showMembers = $derived(!isUnclaimed && !rosterWithheld && (members.length > 0 || hasStanding || isAdmin));
  let showGovernance = $derived(
    canSeeGovernance && (governanceDocs.length > 0 || recentProposals.length > 0 || hasStanding || isAdmin)
  );
  // The atproto handle a claim proved (docs/adr/062), read off the DID
  // rather than the domain column — see lib/atproto.js for why. It counts
  // toward About on its own: a patch whose only public fact is its handle
  // still has something to say about what it is.
  let atprotoHandle = $derived(handleFromDID(node?.did));

  // What this capped list is not showing. Read off the server's count
  // rather than off a second fetch: upcoming_event_count is counted under
  // exactly the gates GET /api/v1/events applies, so the two can only
  // disagree by the page size — which is the whole gap this reports.
  let moreEvents = $derived(
    Math.max(0, (node?.upcoming_event_count ?? recentEvents.length) - recentEvents.length)
  );
  // What this capped list is not showing, the same way the events glimpse
  // has always reported it. A press running seven contests published three
  // rows with the same title and said nothing about the other four; its
  // founder found them by opening her personal export.
  let moreProposals = $derived(Math.max(0, proposalTotal - recentProposals.length));

  // When each one was opened, so three rows reading "Council election" are
  // three different contests rather than one thing shown three times. An
  // open one says when it closes instead, which is the fact somebody
  // looking at it still has to act on (F-058).
  function proposalWhen(p) {
    if (p.status === 'open' && p.voting_ends_at) return `closes ${formatDay(p.voting_ends_at)}`;
    return formatDay(p.created_at);
  }

  let writtenLocations = $derived(locationsOf(node).filter((l) => (l.address || '').trim()));
  let showAbout = $derived(!!node?.website || (node?.links?.length ?? 0) > 0 || writtenLocations.length > 0 || !!node?.image_url || !!atprotoHandle);

  // The viewer's standing and the count it moves, as one value so the effect
  // below re-runs when either changes and not on every reload of the node
  // that changes neither.
  let standingKey = $derived(`${membershipRole}|${isAdmin}|${node?.member_count ?? ''}|${node?.follower_count ?? ''}`);

  // Keyed on the slug and on whether governance is readable, because the
  // head's payload can arrive after this mounts: a container may render the
  // glimpses the moment a reader pulls, with standing still in flight.
  $effect(() => {
    const s = slug;
    // Read so the effect re-runs when standing arrives: the head's payload
    // can land after a pull has already mounted this.
    const gov = canSeeGovernance;
    // Read so the effect re-runs when it lands, for the same reason `gov` is:
    // a container may mount the glimpses before the head's payload resolves,
    // and a lining filtered on a stale '' never un-filters.
    const lining = liningStatus;
    // Read so joining, following or leaving reloads the rooms. None of the
    // three above usually moves when standing does, so the head's count went
    // up while the member list under it stayed as it was (F-051).
    void standingKey;
    if (s && active) loadActivity(gov, lining);
  });

  async function loadActivity(wantGovernance, liningState) {
    // Unclaimed patches carry no governance and no membership (docs/adr/039)
    // — absence, not an empty state — so neither fetch runs for one.
    const asked = slug;
    loaded = false;
    const [eventData, memberData, proposalData, charterData] = await Promise.all([
      api(`events?node_slug=${encodeURIComponent(slug)}&from=${encodeURIComponent(upcomingFrom())}&limit=${GLIMPSE_EVENTS}`).catch(() => ({ items: [] })),
      (isUnclaimed ? Promise.resolve({ items: [] }) : api(`nodes/${slug}/members?limit=12`)).catch(() => ({ items: [] })),
      (wantGovernance ? api(`nodes/${slug}/proposals?limit=3`) : Promise.resolve({ items: [] })).catch(() => ({ items: [] })),
      (wantGovernance ? api(`nodes/${slug}/governance`) : Promise.resolve({ items: [] })).catch(() => ({ items: [] })),
    ]);
    // A page only ever asks about one patch; a docked profile can be handed
    // another one mid-flight, and four rooms from the patch the reader left
    // would land under the patch they chose.
    if (asked !== slug) return;
    recentEvents = eventData.items || eventData || [];
    // Admins plus members, never followers (CONTEXT.md "Member count"). The
    // endpoint hands insiders the follower rows too, which belong to the
    // members room's own page, not to a glimpse headed "Members".
    members = (memberData.items || memberData || []).filter((m) => m.role !== 'follower');
    memberTotal = node?.member_count ?? members.length;
    publicMemberList = memberData.public_member_list || 'everyone';
    recentProposals = proposalData.items || proposalData || [];
    proposalTotal = proposalData.total ?? recentProposals.length;
    votesOwed = proposalData.awaiting_your_vote ?? 0;
    recordWithheld = proposalData.public_governance_record === 'nobody';
    // A pristine or stale lining is the project's own text, shipped in the
    // binary and byte-identical on every patch on the quilt, so a row for it
    // says nothing and put an identical line on every profile
    // (docs/adr/2026-09-18-the-default-should-match-the-assumption.md
    // decision 8). A diverged one is the patch's own writing and stays: that
    // is the fact docs/adr/037 wants legible, and it is what the "Amended
    // lining" badge is pointing at.
    //
    // Presentation only. The lining is still publicly readable at its own
    // URL in every case, which is the pin ADR 037 set and this does not move.
    const liningDiverged = liningState === 'diverged';
    governanceDocs = (charterData.items || charterData || [])
      .filter((d) => liningDiverged || d.kind !== 'lining');
    governancePublishedOnly = charterData.published_only === true;
    loaded = true;
  }

  function go(path) {
    return (e) => { e.preventDefault(); navigate(path); };
  }

  // Website first, then the list. An address that may not be an href
  // (lib/links.js) is left out, never drawn as a dead button.
  let patchLinks = $derived(
    [
      node?.website ? { href: httpHref(node.website), text: linkHost(node.website) } : null,
      ...(node?.links ?? []).map((l) => ({ href: httpHref(l.url), text: l.label || linkHost(l.url) })),
    ].filter((l) => l && l.href),
  );

  // What the pill calls a proposal's outcome, read off `state` before
  // `status` the way the proposals list does.
  //
  // Two outcomes carry `status = 'rejected'` without anybody having rejected
  // anything: a vote whose window closed under quorum (lapsed, docs/adr/097)
  // and an election that seated nobody (unsettled, holdover — docs/adr/051).
  // The schema's CHECK has no word for either, so printing the column put
  // REJECTED in error red under the name of a candidate the patch had simply
  // not voted on. The pill is the link's accessible name too, so the word is
  // the whole fix on both counts.
  function outcomeWord(p) {
    // The words a reader can place, not the state names. CONTEXT.md's rule
    // for a lapse is that every surface says "not decided"; this one said
    // "lapsed". Its election-shaped sibling said "unsettled", which reads
    // as easily as "still running" as it does as "ended undecided" — the
    // reading a founder actually took (F-107).
    if (p.state === 'lapsed') return 'not decided';
    if (p.state === 'unsettled') return 'nobody elected';
    // A sense check is asked and closed, never approved or rejected.
    if (p.sense_check) return senseRowWord(p);
    // A direct change was applied, not approved: nobody voted on it, and
    // the proposals list and the Record both say so (F-021).
    if (isDirectRow(p)) return 'applied';
    return p.status;
  }
</script>

{#if node}
  <!-- Glimpses: one per room, each its own door.
       About sits first: it says what this patch *is*, and the events
       under it read differently once you know. ADR 042 originally led
       with Events on the argument that a stranger off a flyer wants
       what's on tonight — About is short enough (a link or two and a
       line of address) that it costs almost no scroll to answer "what
       am I looking at" first. -->
  {#if showAbout}
    <section class="profile-section">
      <h3 class="section-title static">About</h3>
      <!-- The patch's own picture, held wherever it keeps it
           (docs/adr/007). Above the links because it answers "what am I
           looking at" faster than a domain name does. -->
      {#if node.image_url}
        <img class="patch-image" src={node.image_url} alt={node.image_alt} loading="lazy" />
        {#if node.image_ai === 'generated'}
          <p class="image-ai"><MadeWithAI value={node.image_ai} image /></p>
        {/if}
      {/if}
      <!-- The patch's links, as buttons: the website first, then the list
           in the order its admins keep it
           (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). They were
           small text links, which is a fine way to list references and a
           poor way to answer a visitor off a bio link, who came to press
           one. A button with no label says where it goes. -->
      {#if patchLinks.length > 0}
        <ul class="link-list">
          {#each patchLinks as link}
            <li>
              <a href={link.href} class="lt-btn lt-btn-secondary link-button" target="_blank" rel="noopener noreferrer">
                {link.text}
              </a>
            </li>
          {/each}
        </ul>
      {/if}
      <PatchLocationsList locations={writtenLocations} />
      <!-- The handle is written past tense on purpose (docs/adr/062):
           the binding was checked once, when the claim was verified, and
           nothing re-checks it afterwards. A checkmark or a present-tense
           "verified" badge would promise a check that is not running. -->
      {#if atprotoHandle}
        <p class="about-handle">
          <span class="handle">@{atprotoHandle}</span>
          <span class="handle-note lt-muted">atproto handle, proved when this patch was claimed</span>
        </p>
      {/if}
    </section>
  {/if}

  {#if showEvents}
    <section class="profile-section">
      <div class="section-head">
        <a class="section-title" href="/patches/{slug}/events" onclick={go(`/patches/${slug}/events`)}>Events</a>
        {#if postingRight !== 'none'}
          <a
            class="section-action"
            href="/events/new?node={slug}"
            onclick={go(`/events/new?node=${slug}`)}
          >{postingRight === 'direct' ? 'New event' : 'Suggest an event'}</a>
        {/if}
      </div>
      {#if isUnclaimed && recentEvents.length > 0}
        <!-- Every event on an unclaimed patch is community-submitted —
             derived from the patch's status, shown once (docs/adr/026). -->
        <p class="community-note"><span class="lt-pill">Community-submitted</span></p>
      {/if}
      {#if recentEvents.length > 0}
        <div class="event-list">
          {#each recentEvents as event (event.id)}
            <!-- Stacked, not one line. Title and location used to compete
                 for a single row where location never yielded, so a full
                 postal address squeezed the title to one letter. Nothing
                 here can clip the other: the column is fixed, and the
                 block owns the rest. -->
            <a href="/events/{event.id}" class="event-item" onclick={go(`/events/${event.id}`)}>
              <span class="event-when">
                <span class="event-date">{formatEventDate(event.starts_at, event.timezone)}</span>
                <span class="event-time">{formatEventTime(event.starts_at, event.timezone)}</span>
              </span>
              <span class="event-info">
                <span class="event-name">{event.title}</span>
                {#if event.location}
                  <!-- Clamped to one line. A location is name-first
                       (docs/adr/046), so the ellipsis eats the postal
                       tail and keeps the venue. -->
                  <span class="event-location lt-muted">{event.location}</span>
                {/if}
                {#if event.repeats}
                  <span><EventRowFacts {event} /></span>
                {/if}
                {#if listAiValue(event)}
                  <span><MadeWithAI value={listAiValue(event)} /></span>
                {/if}
              </span>
            </a>
          {/each}
        </div>
        {#if moreEvents > 0}
          <!--
            The head states the patch's whole upcoming count and this list
            is capped at three, so a choir with four rehearsals read
            "4 Upcoming Events" over three of them and said nothing about
            the fourth. The count is the right number — a venue with forty
            shows must not advertise three — so the glimpse is what has to
            admit it is a glimpse.
          -->
          <a
            class="glimpse-more"
            href="/patches/{slug}/events"
            onclick={go(`/patches/${slug}/events`)}
          >{moreEvents} more upcoming</a>
        {/if}
      {:else if loaded}
        <p class="glimpse-empty lt-muted">No upcoming events.</p>
      {/if}
    </section>
  {/if}

  <PatchGlimpseNotices {slug} {membershipRole} {isUnclaimed} {active} />
  <PatchGlimpseHelp {slug} {membershipRole} {isUnclaimed} {active} />

  <!-- Members: the public list ADR 006 designed, which the profile never
       showed. Hidden memberships are filtered server-side. -->
  {#if showMembers}
    <section class="profile-section">
      <div class="section-head">
        <a class="section-title" href="/patches/{slug}/members" onclick={go(`/patches/${slug}/members`)}>{rosterAdminsOnly ? 'Admins' : 'Members'}</a>
        <!-- The total belongs to a section headed Members. Beside "Admins"
             it would count people the list below deliberately omits. -->
        {#if !rosterAdminsOnly && members.length > 0 && memberTotal > members.length}
          <span class="section-meta lt-muted">{memberTotal}</span>
        {/if}
      </div>
      {#if members.length > 0}
        <div class="member-list">
          {#each members as m (m.id)}
            <a href="/users/{m.username}" class="member-chip" onclick={go(`/users/${m.username}`)} title="{m.display_name || m.username} · {m.role}">
              <span class="lt-avatar member-avatar">
                {#if m.avatar_url}
                  <img src={m.avatar_url} alt="" />
                {:else}
                  {(m.display_name || m.username || '?')[0].toUpperCase()}
                {/if}
              </span>
              <span class="member-name">{m.display_name || m.username}</span>
            </a>
          {/each}
        </div>
      {:else if loaded}
        <p class="glimpse-empty lt-muted">No members yet.</p>
      {/if}
    </section>
  {/if}

  {#if showGovernance}
    <section class="profile-section">
      <div class="section-head">
        <a class="section-title" href="/patches/{slug}/governance" onclick={go(`/patches/${slug}/governance`)}>Governance</a>
        <!-- The named door a patch's own blurb points at when it says the
             minutes are posted here. It renders only when this viewer has at
             least one document to open, so a patch that has published
             nothing never grows a door onto an empty room (docs/adr/042:
             every door names a room, and no false ones). -->
        {#if votesOwed > 0}
          <a class="section-action waiting" href="/patches/{slug}/governance/proposals" onclick={go(`/patches/${slug}/governance/proposals`)}>{votesOwed} to vote on</a>
        {/if}
        {#if governanceDocs.length > 0}
          <a
            class="section-action"
            href="/patches/{slug}/governance/docs"
            onclick={go(`/patches/${slug}/governance/docs`)}
          >Documents</a>
        {/if}
      </div>
      {#if governanceDocs.length > 0 || recentProposals.length > 0}
        <div class="doc-list">
          {#each governanceDocs as doc (doc.id)}
            <a
              class="row-item"
              href="/patches/{slug}/governance/docs/{doc.id}"
              onclick={go(`/patches/${slug}/governance/docs/${doc.id}`)}
            >
              <span class="row-title">{doc.title}</span>
              {#if doc.version}<span class="row-meta lt-muted">v{doc.version}</span>{/if}
            </a>
          {/each}
          {#each recentProposals as proposal (proposal.id)}
            {@const outcome = outcomeWord(proposal)}
            <a
              class="row-item"
              href="/patches/{slug}/governance/{proposal.id}"
              onclick={go(`/patches/${slug}/governance/${proposal.id}`)}
            >
              <span class="row-title">{proposal.title}</span>
              <span class="row-meta lt-muted">{proposal.sense_check ? 'Sense check, ' : ''}{proposalWhen(proposal)}</span>
              <!-- Red is for a decision the patch made. Lapsed and unsettled
                   are absences, so they keep the pill's muted default. -->
              <span
                class="lt-pill proposal-status"
                class:status-open={outcome === 'open'}
                class:status-accepted={outcome === 'accepted' || outcome === 'approved' || outcome === 'applied'}
                class:status-rejected={outcome === 'rejected'}
                class:lt-tone-primary={outcome === 'open'}
                class:lt-tone-success={outcome === 'accepted' || outcome === 'approved' || outcome === 'applied'}
                class:lt-tone-error={outcome === 'rejected'}
              >{outcome}</span>
            </a>
          {/each}
          {#if moreProposals > 0}
            <a
              class="glimpse-more"
              href="/patches/{slug}/governance/proposals"
              onclick={go(`/patches/${slug}/governance/proposals`)}
            >{moreProposals} more</a>
          {/if}
        </div>
      {:else if loaded}
        <!-- Two kinds of empty, two sentences. A viewer who is shown only
             what the patch published must not read "nothing recorded" and
             take it for the patch's whole record. -->
        <p class="glimpse-empty lt-muted">
          {#if recordWithheld}
            Proposals and decisions here are not public.
          {:else if governancePublishedOnly}
            Nothing published yet.
          {:else}
            Nothing recorded yet.
          {/if}
        </p>
      {/if}
    </section>
  {/if}
{/if}

<style>
  .profile-section {
    border-top: 1px solid var(--color-border);
    padding: 1.25rem 0;
  }

  .section-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.75rem;
    margin-bottom: 0.75rem;
  }

  .section-title {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--color-text-muted);
    text-decoration: none;
  }

  /* A heading that is a door gets to look like one on hover; About is the
     one section that names identity rather than a room, so it stays inert. */
  a.section-title:hover {
    color: var(--color-text);
    text-decoration: underline;
  }

  .section-title.static {
    display: block;
    margin-bottom: 0.75rem;
  }

  .section-action,
  .section-meta {
    font-size: 0.78rem;
    font-weight: 500;
    color: var(--color-primary);
    text-decoration: none;
    flex-shrink: 0;
  }

  .section-action:hover {
    text-decoration: underline;
  }
  .section-action.waiting { color: var(--color-error); font-weight: 600; margin-left: auto; }

  .glimpse-empty {
    font-size: 0.85rem;
    padding: 0.25rem 0;
  }

  .glimpse-more {
    display: inline-block;
    margin-top: 0.4rem;
    font-size: 0.85rem;
    color: var(--color-text-muted);
    text-decoration: none;
  }

  .glimpse-more:hover {
    color: var(--color-text);
    text-decoration: underline;
  }

  /* Events */
  .community-note {
    margin-bottom: 0.5rem;
  }

  .event-list,
  .doc-list {
    display: flex;
    flex-direction: column;
  }

  .event-item,
  .row-item {
    display: flex;
    gap: 0.75rem;
    padding: 0.5rem;
    text-decoration: none;
    color: var(--color-text);
    border-radius: var(--radius);
    transition: background 100ms ease;
  }

  .event-item:hover,
  .row-item:hover {
    background: var(--color-overlay);
    text-decoration: none;
  }

  /* Governance rows stay one line: a charter title and a status chip fit,
     and nothing there carries an address. */
  .row-item {
    align-items: center;
    justify-content: space-between;
  }

  .row-title {
    font-size: 0.88rem;
    font-weight: 500;
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* An event row is two columns, each stacked. Baseline alignment puts the
     date on the title's first line rather than centring a two-line column
     against a two-line block. */
  .event-item {
    align-items: baseline;
  }

  .event-when {
    display: flex;
    flex-direction: column;
    min-width: 5rem;
    flex-shrink: 0;
  }

  .event-date {
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-primary);
  }

  .event-time {
    font-size: 0.72rem;
    color: var(--color-text-muted);
  }

  /* min-width: 0 is what lets the children below actually ellipsize — a
     flex item's default min-width: auto refuses to shrink past its
     content, which is how the old single-line row got clipped instead. */
  .event-info {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
  }

  .event-name {
    font-size: 0.88rem;
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .event-location {
    font-size: 0.78rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .row-meta {
    font-size: 0.75rem;
    flex-shrink: 0;
  }

  /* About */
  .image-ai {
    margin: 0 0 0.5rem;
  }

  .patch-image {
    display: block;
    width: 100%;
    height: auto;
    border-radius: var(--radius);
    margin-bottom: 0.75rem;
  }

  .link-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  /* Full width, the same size whatever the label says. Liquid Textile
     already gives a button a thumb's height on a touch screen. A long
     label wraps inside its button. */
  .link-button {
    display: flex;
    width: 100%;
    justify-content: center;
    text-align: center;
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .about-handle {
    margin-top: 0.5rem;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.4rem;
  }

  .about-handle .handle {
    font-size: 0.88rem;
    font-family: var(--font-mono);
    word-break: break-all;
  }

  .about-handle .handle-note {
    font-size: 0.78rem;
  }

  /* Members */
  .member-list {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }

  .member-chip {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.25rem 0.55rem 0.25rem 0.25rem;
    border: 1px solid var(--color-border);
    border-radius: 999px;
    text-decoration: none;
    color: var(--color-text);
    transition: background 100ms ease;
  }

  .member-chip:hover {
    background: var(--color-overlay);
    text-decoration: none;
  }

  .member-avatar {
    --lt-avatar-size: 22px;
    /* A crowd of them: a whisper of ground, and an initial kept legible
       at 22px (Liquid Textile's 0.4 of the size would be under 9px). */
    background: var(--color-overlay);
    color: var(--color-text-muted);
    font-size: 0.7rem;
    font-weight: 700;
  }

  .member-name {
    font-size: 0.8rem;
    font-weight: 500;
    max-width: 9rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Proposals */
  .proposal-status {
    flex-shrink: 0;
  }
</style>
