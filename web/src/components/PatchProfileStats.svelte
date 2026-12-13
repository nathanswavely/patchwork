<script>
  /*
   * The stat row: followers, members, upcoming events, the number
   * above its word. Every figure is a server total. The events one
   * used to be recentEvents.length — a capped page of rows reported
   * as a count, so a venue with forty shows advertised five
   * (CONTEXT.md "Upcoming events").
   *
   * Followers lead and are always shown, because a band with three
   * members and four hundred followers is a band, and the head used
   * to state only the three. The two are never summed (CONTEXT.md
   * "Member count", "Follower count"). An unclaimed patch has no
   * members stat: nobody can be a member of a patch nobody runs,
   * so its zero would be structure dressed as a small community.
   *
   * A figure is a link only where the viewer can open what it
   * leads to. Followers lead nowhere: there is no public list of
   * who follows a patch. Members lead to the roster only for a
   * viewer it will show somebody to (docs/adr/095). Upcoming
   * events lead to the calendar, which everyone can read.
   *
   * The people figures are on the quilt row, so a seeded head
   * states them on the first frame. The upcoming one may not be,
   * and the all-time `event_count` beside it on that row must not
   * stand in for it, so its slot holds a placeholder until the
   * payload lands rather than arriving wrong and correcting
   * itself.
   */
  import { navigate } from '../stores/router.svelte.js';

  // `node` is the seed or the payload, whichever the head holds; `loaded`
  // is the payload half, null until it lands. `docked` sets the row left
  // the way the docked head sets its text.
  let { node, loaded = null, slug = '', isUnclaimed = false, docked = false } = $props();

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

<ul class="profile-stats" class:docked>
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

<style>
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

  .profile-stats.docked {
    justify-content: flex-start;
  }

  .docked .stat {
    align-items: flex-start;
  }
</style>
