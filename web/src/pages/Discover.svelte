<script>
  /**
   * Discovery mode (docs/adr/075).
   *
   * The quilt shows everything and asks nothing; this surface asks one
   * question and shows a short answer. That is the whole distinction between
   * the two, and it is why there is no canvas here — a canvas is the
   * show-everything gesture, and putting one on this page would collapse it
   * back into `/`.
   *
   * Standing and public: re-enterable from the rail, reachable by anonymous
   * visitors, never spent. It was `/welcome`'s steps 2 and 3, shown once to
   * signed-in newcomers and then destroyed; the orientation step it used to
   * share a file with stays gated where docs/adr/040 put it.
   *
   * It ends in follows rather than navigation — people leave with
   * relationships, which is what makes My Quilt worth having next visit.
   *
   * No per-person state anywhere: nothing is stored about who saw what, and
   * the page behaves identically for a stranger and a regular.
   */
  import { Check, Heart, CalendarBlank } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import {
    getRankedTags, areTagsLoaded, getTagCounts,
    getNotFollowingOnly, toggleNotFollowingOnly,
  } from '../stores/quilt.svelte.js';
  import { notFollowingYet } from '../lib/notFollowing.js';
  import { getMembershipRoles, getPendingMembershipSlugs, loadMemberships } from '../stores/memberships.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { colorForTag, textOnColor } from '../lib/quiltTheme.js';
  import { formatDay, upcomingFrom, dayEnd } from '../lib/datetime.js';

  // --- The question ---
  // The shortlist is the instance's most-worn tags (docs/adr/075). Never a
  // baked-in vocabulary: a disc golf quilt surfaces its own.
  const SHORTLIST_SIZE = 8;
  let rankedTags = $derived(getRankedTags());
  // How many patches wear each tag, whole-quilt and public — the same number
  // the ranking is built from, said out loud. docs/adr/022 refused these on
  // the filter chips and still does: those narrow scoped surfaces and the
  // events list, where a whole-quilt patch count is a different quantity.
  // The question is the one place it is simply true — no scope, no lens, and
  // the person is choosing rather than narrowing.
  let tagCounts = $derived(getTagCounts());
  let shortlist = $derived(rankedTags.slice(0, SHORTLIST_SIZE));
  let remainingTags = $derived(rankedTags.slice(SHORTLIST_SIZE));
  let showAllTags = $state(false);
  let visibleTags = $derived(showAllTags ? rankedTags : shortlist);

  let selectedInterests = $state(new Set());

  function toggleInterest(tag) {
    const next = new Set(selectedInterests);
    if (next.has(tag)) next.delete(tag);
    else next.add(tag);
    selectedInterests = next;
  }

  // 'ask' defers the wall of results until the person has said something —
  // the Zillow front door, which asks "where?" rather than rendering four
  // thousand listings with facets alongside. A quilt whose admin has curated
  // no vocabulary has no question to ask, so it opens on the answer.
  //
  // Gated on the vocabulary having actually loaded: an empty `rankedTags`
  // before the round-trip resolves is not a quilt without tags, and reading
  // it as one sent every visitor straight past the question.
  let phase = $state('ask');
  $effect(() => {
    if (areTagsLoaded() && rankedTags.length === 0) phase = 'answer';
  });

  // --- The answer ---
  let allPatches = $state([]);
  let patchesLoaded = $state(false);
  // patch id -> the soonest upcoming event on it.
  let nextEventByNode = $state(new Map());

  // How far ahead "something coming up" looks. The page asked for 200
  // upcoming events, the server answers at most 100, and on a busy quilt a
  // hundred is a couple of weeks: a patch whose next night was in week three
  // read as having nothing on. It asks for a window instead, and every page
  // of it.
  const COMING_UP_DAYS = 30;

  async function loadAnswer() {
    try {
      // The list sorts starts_at ascending, so the first row seen for a
      // patch is its next event. This is the "what is happening on it" half
      // of the engine: a fact about the world, self-refreshing as the
      // calendar moves, and the same for every viewer.
      const now = new Date();
      const until = new Date(now.getFullYear(), now.getMonth(), now.getDate() + COMING_UP_DAYS);
      const [treeResp, events] = await Promise.all([
        api('nodes/tree'),
        allPages('events', { from: upcomingFrom(), to: dayEnd(until) }).catch(() => []),
      ]);
      const tree = treeResp.tree || treeResp;
      allPatches = (tree.children || []).filter((p) => p.slug);

      const next = new Map();
      for (const e of events) {
        if (e.node_id && !next.has(e.node_id)) next.set(e.node_id, e);
      }
      nextEventByNode = next;
    } catch {
      allPatches = [];
    }
    patchesLoaded = true;
  }

  $effect(() => {
    if (phase === 'answer' && !patchesLoaded) loadAnswer();
  });

  function matchesInterests(p) {
    return (p.tags || []).some((t) => selectedInterests.has(t));
  }

  // Ordered by what is actually happening: a patch with something coming up
  // leads, soonest first, then the rest by name. Deliberately not by member
  // or follower count — docs/adr/015 established that ranking a field of
  // zeros invents a winner, and on a directory-seeded quilt almost every
  // patch is a zero. A date is a fact; a count of nothing is not a ranking.
  function byWhatIsHappening(a, b) {
    const ea = nextEventByNode.get(a.id);
    const eb = nextEventByNode.get(b.id);
    if (ea && eb) return ea.starts_at.localeCompare(eb.starts_at) || a.name.localeCompare(b.name);
    if (ea) return -1;
    if (eb) return 1;
    return (a.name || '').localeCompare(b.name || '');
  }

  // "Not following yet" (issue #579): the same lens the patch list offers,
  // kept in the same store so it travels between the two. A signed-in
  // reader only: signed out there is no standing to read. Standing comes
  // from the tree row and from the membership store, which walks every
  // page, so the lens is right past the twentieth patch.
  let notFollowingActive = $derived(isLoggedIn() && getNotFollowingOnly());
  // Patches followed from here while the lens is on stay listed until it
  // is next switched (lib/notFollowing.js).
  let keptWhileNarrowed = $state(new Set());
  function pressNotFollowing() {
    keptWhileNarrowed = new Set();
    toggleNotFollowingOnly();
  }
  let pool = $derived(
    notFollowingActive
      ? notFollowingYet(allPatches, { roleOf: (p) => roles.get(p.slug), kept: keptWhileNarrowed })
      : allPatches
  );

  let matching = $derived.by(() => {
    const list = selectedInterests.size === 0
      ? [...pool]
      : pool.filter(matchesInterests);
    return list.sort(byWhatIsHappening);
  });

  let others = $derived.by(() => {
    if (selectedInterests.size === 0) return [];
    return pool.filter((p) => !matchesInterests(p)).sort(byWhatIsHappening);
  });

  let showOthers = $state(false);

  // --- Follows: the thing people leave with ---
  let roles = $derived(getMembershipRoles());
  // A join request nobody has answered yet. The role map holds active rows
  // only, so without asking for this the requester would be shown a Follow
  // button the server refuses with a 409 (memberships.go: "membership
  // request already pending").
  let requested = $derived(getPendingMembershipSlugs());
  let busy = $state(new Set());

  function isFollowing(slug) {
    return roles.get(slug) === 'follower';
  }

  /**
   * Where the viewer already stands, for the rows Follow has nothing to
   * offer. Following and never-met are the two states this page is built
   * for and they keep the button; every other standing gets a statement,
   * because Follow here posts a join the server refuses — 409 "already a
   * member" for a member or an admin, 409 "membership request already
   * pending" for a request still out (memberships.go). An absent door
   * beats a 403 at the end of a ceremony (docs/adr/042).
   *
   * The words are the relationship row's own (PatchRelationship's
   * STANDING): a reader meeting "Member" here and "Member" on the patch's
   * page should not have to work out whether they mean the same thing.
   */
  function standingLabel(slug) {
    if (requested.has(slug)) return 'Requested';
    const role = roles.get(slug);
    if (role === 'admin') return 'Admin';
    if (role === 'member') return 'Member';
    return null;
  }

  async function toggleFollow(patch) {
    // Anonymous visitors reach this page by design, so Follow is a prompt to
    // sign in rather than a button that fails — the pattern SocialHome uses.
    if (!isLoggedIn()) {
      navigate('/login');
      return;
    }
    const slug = patch.slug;
    if (busy.has(slug)) return;
    busy = new Set(busy).add(slug);
    const following = isFollowing(slug);
    try {
      if (following) {
        await api(`nodes/${slug}/leave`, { method: 'POST' });
      } else {
        await api(`nodes/${slug}/join`, { method: 'POST', body: { role: 'follower' } });
        // Under "Not following yet" the row just followed stays put.
        if (notFollowingActive) keptWhileNarrowed = new Set(keptWhileNarrowed).add(patch.id);
      }
      await loadMemberships();
    } catch (err) {
      showToast(err.message || 'Something went wrong', 'error');
    } finally {
      const next = new Set(busy);
      next.delete(slug);
      busy = next;
    }
  }

  let followedHere = $derived(
    [...allPatches].filter((p) => isFollowing(p.slug)).length
  );

  // --- The bulletin's offer (docs/adr/076) ---
  // Two named choices, neither pre-selected. Not a checkbox: docs/adr/040
  // deleted one from Welcome, and while what it removed was a *signature*
  // and this is a *setting*, the register binds — a pre-checked box would be
  // default-on wearing opt-in's clothes.
  //
  // It lives at the end of the discovery flow rather than in onboarding
  // because onboarding is spent: everyone already on a live instance would
  // otherwise never be offered it.
  //
  // Shown only until it is answered. Declining writes an explicit "no",
  // which is what makes it distinguishable from never having been asked —
  // and what stops the offer coming back every visit.
  const BULLETIN = 'quilt.bulletin';
  let bulletinDecided = $state(true); // assume answered until told otherwise
  let bulletinChannels = $state([]);
  let bulletinSaving = $state(false);

  async function loadBulletinOffer() {
    if (!isLoggedIn()) return;
    try {
      const data = await api('notifications/preferences');
      bulletinChannels = data.channels || [];
      for (const cat of data.categories || []) {
        for (const t of cat.types || []) {
          if (t.type === BULLETIN) bulletinDecided = !!t.decided;
        }
      }
    } catch {
      // A preferences endpoint that will not answer is no reason to press
      // an offer on someone.
      bulletinDecided = true;
    }
  }

  $effect(() => {
    if (phase === 'answer') loadBulletinOffer();
  });

  async function answerBulletin(enabled) {
    if (bulletinSaving) return;
    bulletinSaving = true;
    try {
      await api('notifications/preferences', {
        method: 'PUT',
        body: {
          preferences: bulletinChannels.map((channel) => ({
            type: BULLETIN, channel, enabled,
          })),
        },
      });
      bulletinDecided = true;
      showToast(
        enabled ? "You'll get a note once a month." : 'No bulletin then.',
        'success',
      );
    } catch (err) {
      showToast(err.message || 'Something went wrong', 'error');
    } finally {
      bulletinSaving = false;
    }
  }
</script>

<!-- One follow control, rendered in both patch lists. Standing that Follow
     cannot change — member, admin, or a request already made — is stated
     rather than offered: the button would only be refused. -->
{#snippet followControl(patch)}
  {@const standing = standingLabel(patch.slug)}
  {#if standing}
    <span class="standing-chip" class:awaiting={standing === 'Requested'}>{standing}</span>
  {:else}
    {@const following = isFollowing(patch.slug)}
    <button
      class="lt-btn follow-btn"
      class:following
      class:lt-btn-secondary={!following}
      onclick={() => toggleFollow(patch)}
      disabled={busy.has(patch.slug)}
      aria-pressed={following}
    >
      {#if following}
        <Heart size={12} weight="fill" />
        Following
      {:else}
        Follow
      {/if}
    </button>
  {/if}
{/snippet}

<div class="discover">
  {#if phase === 'ask'}
    <div class="panel">
      <h1>What are you drawn to?</h1>
      <p class="subtitle">
        Pick a few and we'll pull up the patches that match. These are the
        tags this quilt actually wears, most-worn first.
      </p>

      <div class="tag-grid">
        {#each visibleTags as tag (tag)}
          <button
            class="tag-chip lt-resin"
            class:selected={selectedInterests.has(tag)}
            style="--lt-resin-color: {colorForTag(tag)}; {selectedInterests.has(tag) ? `background: ${colorForTag(tag)}; border-color: ${colorForTag(tag)}; color: ${textOnColor(colorForTag(tag))};` : `border-color: ${colorForTag(tag)}40;`}"
            aria-pressed={selectedInterests.has(tag)}
            onclick={() => toggleInterest(tag)}
          >
            {#if selectedInterests.has(tag)}
              <Check size={14} weight="bold" />
            {/if}
            {tag}
            <span class="tag-count">{tagCounts[tag] || 0}</span>
          </button>
        {/each}
      </div>

      {#if !showAllTags && remainingTags.length > 0}
        <button class="show-all-link" onclick={() => (showAllTags = true)}>
          Show all tags ({remainingTags.length} more)
        </button>
      {/if}

      {#if selectedInterests.size > 0}
        <p class="counter">{selectedInterests.size} selected</p>
      {/if}

      <div class="bottom-bar">
        <button
          class="lt-btn cta-btn"
          class:lt-btn-primary={selectedInterests.size > 0}
          class:lt-btn-secondary={selectedInterests.size === 0}
          onclick={() => (phase = 'answer')}
        >
          {selectedInterests.size > 0 ? 'Show me patches' : 'Pick at least one'}
        </button>
        <button
          class="skip-link"
          onclick={() => { selectedInterests = new Set(); phase = 'answer'; }}
        >
          Show me everything instead
        </button>
      </div>
    </div>

  {:else}
    <div class="panel">
      {#if rankedTags.length > 0}
        <button class="back-link" onclick={() => (phase = 'ask')}>&larr; Ask me again</button>
      {/if}

      {#if !patchesLoaded}
        <p class="subtitle">Looking…</p>
      {:else if allPatches.length === 0}
        <!-- Nothing to find yet. The natural first act is making something
             for the next person to find. -->
        <h1>Nothing here yet</h1>
        <p class="subtitle">
          No patches on this quilt so far. Add one, and the next person who
          comes looking will have something to find.
        </p>
        <div class="bottom-bar">
          <button class="lt-btn lt-btn-primary cta-btn" onclick={() => navigate('/patches/new')}>
            Add a patch
          </button>
        </div>
      {:else}
        <h1>{selectedInterests.size > 0 ? 'Patches you might like' : 'Everything on this quilt'}</h1>
        <p class="subtitle">
          {matching.length}
          {matching.length === 1 ? 'patch' : 'patches'}{selectedInterests.size > 0 ? ' match what you picked' : ''}{'. '}The ones with something coming up are first.
        </p>

        {#if isLoggedIn()}
          <!-- Signed out, the lens is absent: nobody there follows anything. -->
          <div class="lens-row">
            <button
              class="lens-toggle"
              class:active={getNotFollowingOnly()}
              aria-pressed={getNotFollowingOnly()}
              onclick={pressNotFollowing}
              title={getNotFollowingOnly()
                ? 'Hiding the patches you follow, belong to or run. Click to show every patch.'
                : 'Hide the patches you already follow, belong to or run'}
            >Not following yet</button>
            {#if notFollowingActive && pool.length === 0}
              <span class="lt-muted">You already follow every patch here.</span>
            {/if}
          </div>
        {/if}

        <div class="patch-list">
          {#each matching as patch (patch.id)}
            {@const nextEvent = nextEventByNode.get(patch.id)}
            <div class="patch-row">
              <div class="patch-dot" style="background: {colorForTag((patch.tags || [])[0])}"></div>
              <div class="patch-info">
                <a
                  class="patch-name"
                  href={`/patches/${patch.slug}`}
                  onclick={(e) => { e.preventDefault(); navigate(`/patches/${patch.slug}`); }}
                >{patch.name}</a>
                <!-- A patch that has moved wears it here (docs/adr/090), so
                     the pointer is visible before somebody follows a patch
                     the community has left. The address itself is on the
                     patch's own page, one tap in. -->
                {#if patch.moved_to}
                  <span class="moved-chip">Moved</span>
                {/if}
                {#if patch.ai_work === true}
                  <span class="moved-chip" title="This patch's admins say its work relies heavily on AI.">AI work</span>
                {/if}
                {#if patch.description}
                  <span class="patch-desc">
                    {patch.description.length > 90 ? patch.description.slice(0, 90) + '…' : patch.description}
                  </span>
                {/if}
                <span class="patch-meta">
                  {#each (patch.tags || []).slice(0, 3) as tag}
                    <span class="meta-tag" style="color: {colorForTag(tag)}">{tag}</span>
                  {/each}
                  <span class="lt-muted">
                    {patch.is_unclaimed
                      ? `${patch.follower_count || 0} following`
                      : `${patch.member_count || 0} members`}
                  </span>
                </span>
                {#if nextEvent}
                  <span class="patch-next">
                    <CalendarBlank size={12} weight="duotone" />
                    {formatDay(nextEvent.starts_at)}{' · '}{nextEvent.title}
                  </span>
                {/if}
              </div>
              {@render followControl(patch)}
            </div>
          {/each}
        </div>

        {#if others.length > 0}
          <button class="show-all-link" onclick={() => (showOthers = !showOthers)}>
            {showOthers ? 'Hide' : 'Show'} the rest of the quilt ({others.length})
          </button>

          {#if showOthers}
            <div class="patch-list">
              {#each others as patch (patch.id)}
                <div class="patch-row">
                  <div class="patch-dot" style="background: {colorForTag((patch.tags || [])[0])}"></div>
                  <div class="patch-info">
                    <a
                      class="patch-name"
                      href={`/patches/${patch.slug}`}
                      onclick={(e) => { e.preventDefault(); navigate(`/patches/${patch.slug}`); }}
                    >{patch.name}</a>
                    {#if patch.moved_to}
                      <span class="moved-chip">Moved</span>
                    {/if}
                    {#if patch.ai_work === true}
                      <span class="moved-chip" title="This patch's admins say its work relies heavily on AI.">AI work</span>
                    {/if}
                    <span class="patch-meta">
                      {#each (patch.tags || []).slice(0, 3) as tag}
                        <span class="meta-tag" style="color: {colorForTag(tag)}">{tag}</span>
                      {/each}
                      <span class="lt-muted">
                        {patch.is_unclaimed
                          ? `${patch.follower_count || 0} following`
                          : `${patch.member_count || 0} members`}
                      </span>
                    </span>
                  </div>
                  {@render followControl(patch)}
                </div>
              {/each}
            </div>
          {/if}
        {/if}

        <div class="bottom-bar">
          {#if followedHere > 0}
            <p class="counter">
              Following {followedHere} {followedHere === 1 ? 'patch' : 'patches'}
            </p>
            <button class="lt-btn lt-btn-primary cta-btn" onclick={() => navigate('/my')}>
              See your quilt
            </button>
          {:else if isLoggedIn()}
            <p class="counter">Follow a few and they become your quilt.</p>
          {:else}
            <p class="counter">Following needs an account. Reading never does.</p>
          {/if}

          {#if isLoggedIn() && !bulletinDecided && bulletinChannels.length > 0}
            <div class="bulletin-offer">
              <p class="bulletin-ask">
                Once a month, we can tell you which patches joined. The whole
                list, in the order they arrived, with nothing picked out for you.
              </p>
              <div class="bulletin-choices">
                <button
                  class="lt-btn lt-btn-secondary"
                  disabled={bulletinSaving}
                  onclick={() => answerBulletin(true)}
                >Tell me who's new</button>
                <button
                  class="btn-plain"
                  disabled={bulletinSaving}
                  onclick={() => answerBulletin(false)}
                >No thanks</button>
              </div>
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .discover {
    max-width: 640px;
    margin: 0 auto;
    padding-bottom: 3rem;
  }

  .panel {
    display: flex;
    flex-direction: column;
  }

  h1 {
    font-size: 1.5rem;
    margin-bottom: 0.5rem;
  }

  .subtitle {
    font-size: 0.9rem;
    color: var(--color-text-muted);
    margin-bottom: 1.5rem;
    line-height: 1.5;
  }

  /* The "Not following yet" lens: a pill that reads pressed when on, the
     list header's control drawn for a page instead of a toolbar. */
  .lens-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    margin: -0.75rem 0 1.25rem;
    font-size: 0.85rem;
  }

  .lens-toggle {
    padding: 4px 12px;
    border: 1px solid var(--color-border);
    border-radius: 999px;
    background-color: transparent;
    font-family: inherit;
    font-size: 0.8rem;
    font-weight: 600;
    color: var(--color-text-muted);
    cursor: pointer;
    transition: background 150ms ease, color 150ms ease, border-color 150ms ease;
  }

  .lens-toggle:hover {
    color: var(--color-text);
    border-color: var(--color-primary);
  }

  .lens-toggle.active {
    background: var(--color-primary);
    border-color: var(--color-primary);
    color: var(--color-btn-on-primary);
  }

  .back-link {
    border: none;
    background: none;
    font-size: 0.82rem;
    color: var(--color-text-muted);
    cursor: pointer;
    padding: 0 0 0.75rem;
    text-align: left;
    align-self: flex-start;
  }

  .back-link:hover {
    color: var(--color-primary);
  }

  .tag-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 0.5rem;
    margin-bottom: 1rem;
  }

  .tag-chip {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.4rem;
    padding: 0.7rem 0.8rem;
    font-size: 0.88rem;
    font-weight: 500;
    border: 1.5px solid;
    border-radius: 6px;
    cursor: pointer;
    transition: all 150ms ease;
    color: var(--color-text);
    /* The tag's own color, tinted into the chip's ground. Liquid Textile's
       resin tints its background too, but this rule sets the background
       and wins, so the tint is made here: 35% in light, 25% in dark, the
       strength the old blended resin had. A picked chip sets its solid
       color inline. */
    --tag-tint: 35%;
    background: color-mix(in srgb, var(--lt-resin-color, transparent) var(--tag-tint), var(--color-surface));
    min-height: 44px;
  }
  :global([data-theme="dark"]) .tag-chip { --tag-tint: 25%; }

  .tag-chip:hover {
    border-color: var(--lt-resin-color, var(--color-border));
  }

  /* Subdued: the tag is the choice, the count is a fact about it. */
  .tag-count {
    font-size: 0.72rem;
    font-weight: 600;
    opacity: 0.65;
    font-variant-numeric: tabular-nums;
  }

  .show-all-link {
    border: none;
    background: none;
    font-size: 0.82rem;
    color: var(--color-primary);
    cursor: pointer;
    padding: 0.5rem 0;
    text-align: left;
    align-self: flex-start;
  }

  .show-all-link:hover {
    text-decoration: underline;
  }

  .counter {
    font-size: 0.82rem;
    color: var(--color-text-muted);
    font-weight: 500;
    margin-bottom: 0.75rem;
  }

  .cta-btn {
    width: 100%;
    padding: 0.75rem;
    font-size: 0.95rem;
  }

  .skip-link {
    border: none;
    background: none;
    font-size: 0.8rem;
    color: var(--color-text-muted);
    cursor: pointer;
    padding: 0.75rem 0;
    text-align: center;
    width: 100%;
  }

  .skip-link:hover {
    color: var(--color-primary);
  }

  .patch-list {
    display: flex;
    flex-direction: column;
    margin-bottom: 1rem;
  }

  .patch-row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem 0;
    border-bottom: 1px solid var(--color-border);
  }

  .patch-row:last-child {
    border-bottom: none;
  }

  .patch-dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    flex-shrink: 0;
  }

  .patch-info {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }

  .patch-name {
    font-size: 0.9rem;
    font-weight: 600;
    color: var(--color-text);
    text-decoration: none;
  }

  .moved-chip {
    align-self: flex-start;
    font-size: 0.7rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    padding: 0.1rem 0.35rem;
    border: 1px solid var(--color-border);
    border-radius: 3px;
    color: var(--color-text-muted);
  }

  .patch-name:hover {
    color: var(--color-primary);
  }

  .patch-desc {
    font-size: 0.78rem;
    color: var(--color-text-muted);
    line-height: 1.4;
  }

  .patch-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    align-items: center;
    font-size: 0.72rem;
  }

  .meta-tag {
    font-weight: 600;
  }

  /* What is happening, stated as a date rather than implied by a rank. */
  .patch-next {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.72rem;
    color: var(--color-primary);
    font-weight: 600;
  }

  .follow-btn {
    flex-shrink: 0;
    padding: 0.35rem 0.8rem;
    font-size: 0.8rem;
    min-width: 90px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.3rem;
  }

  /* Follow = heart, in the same tone as the quilt-view follow button
     (CONTEXT.md "Role mark" — the star is reserved for membership). */
  .follow-btn.following {
    background: color-mix(in srgb, var(--color-error) 8%, transparent);
    border-color: var(--color-error);
    color: var(--color-error);
  }

  /* Standing Follow cannot change: the follow control's footprint, without
     the control. Muted rather than coloured — it reports a state, and the
     two colours in this row already mean following (heart red) and not yet
     (secondary). Italic only for the request, which is a wait rather than
     a standing. */
  .standing-chip {
    flex-shrink: 0;
    padding: 0.35rem 0.8rem;
    font-size: 0.8rem;
    min-width: 90px;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--color-text-muted);
  }

  .standing-chip.awaiting {
    font-style: italic;
  }

  .bottom-bar {
    margin-top: 1rem;
    padding-top: 1rem;
    border-top: 1px solid var(--color-border);
  }

  /* Two named choices, given equal room to be read (docs/adr/076). The
     decline is worded and clickable, like the intro card's "I'll lurk for
     now" — not a greyed-out afterthought beside a primary button. */
  .bulletin-offer {
    margin-top: 1rem;
    padding-top: 1rem;
    border-top: 1px solid var(--color-border);
  }

  .bulletin-ask {
    font-size: 0.82rem;
    color: var(--color-text-muted);
    line-height: 1.5;
    margin-bottom: 0.75rem;
  }

  .bulletin-choices {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
  }

  .btn-plain {
    border: none;
    background: none;
    font-family: inherit;
    font-size: 0.82rem;
    color: var(--color-text-muted);
    cursor: pointer;
    padding: 0.4rem 0;
  }

  .btn-plain:hover {
    color: var(--color-primary);
  }

  @media (min-width: 641px) {
    .tag-grid {
      grid-template-columns: repeat(3, 1fr);
    }
  }
</style>
