<script>
  /**
   * The patch profile's glimpse of its members (docs/adr/042, the public
   * list docs/adr/006 designed and docs/adr/095 gates). Moved out of
   * PatchProfileGlimpses as it stood, when that file reached the size
   * ceiling; the rules and the words are the ones it had there.
   *
   * Beside the heading it also says, to the patch's admins, how many people
   * are asking to join, and reports that number up (`onWaiting`) for the
   * line that sums what is waiting on the viewer.
   */
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';

  let {
    slug = '',
    node = null,
    isAdmin = false,
    isUnclaimed = false,
    membershipRole = '',
    active = true,
    onWaiting = () => {},
  } = $props();

  let loaded = $state(false);
  let members = $state([]);
  let memberTotal = $state(0);
  // What this patch publishes (docs/adr/095), read off the listing that
  // applied it. Without it a follower — an outsider for this purpose — gets
  // the standing clause below, an empty array, and a glimpse announcing
  // "No members yet" about a patch with forty people in it.
  let publicMemberList = $state('everyone');
  // Requests to join that nobody has answered, for the people who answer them.
  let joinAsks = $state(0);

  // Standing is the membership relationship, never instance-admin power.
  let hasStanding = $derived(['follower', 'member', 'admin'].includes(membershipRole));
  // Whoever is not in the room reads the patch's public answer, instance
  // admins excepted — they see every room already, everywhere.
  let rosterInsider = $derived(isAdmin || membershipRole === 'member' || membershipRole === 'admin');
  let rosterWithheld = $derived(!rosterInsider && publicMemberList === 'nobody');
  let rosterAdminsOnly = $derived(!rosterInsider && publicMemberList === 'admins');
  // A withheld list collapses the glimpse rather than showing an empty one:
  // the door it would be is the members page, and that page says why.
  let showMembers = $derived(!isUnclaimed && !rosterWithheld && (members.length > 0 || hasStanding || isAdmin));
  // The viewer's standing and the count it moves, so joining, following or
  // leaving reloads the list under a head whose count just changed (F-051).
  let standingKey = $derived(`${membershipRole}|${isAdmin}|${node?.member_count ?? ''}|${node?.follower_count ?? ''}`);

  $effect(() => {
    void standingKey;
    if (slug && active) load(slug);
  });

  async function load(asked) {
    loaded = false;
    // Unclaimed patches carry no membership (docs/adr/039): absence, not an
    // empty state, so the fetch does not run for one.
    const [memberData, pendingData] = await Promise.all([
      (isUnclaimed ? Promise.resolve({ items: [] }) : api(`nodes/${slug}/members?limit=12`)).catch(() => ({ items: [] })),
      // The admins' own queue, whose member_count is the number waiting.
      (membershipRole === 'admin' && !isUnclaimed ? api(`nodes/${slug}/members?status=pending&limit=1`) : Promise.resolve({})).catch(() => ({})),
    ]);
    if (asked !== slug) return;
    // Admins plus members, never followers (CONTEXT.md "Member count"). The
    // endpoint hands insiders the follower rows too, which belong to the
    // members room's own page, not to a glimpse headed "Members".
    members = (memberData.items || memberData || []).filter((m) => m.role !== 'follower');
    memberTotal = node?.member_count ?? members.length;
    publicMemberList = memberData.public_member_list || 'everyone';
    joinAsks = pendingData?.member_count ?? 0;
    onWaiting(joinAsks);
    loaded = true;
  }

  function go(path) {
    return (e) => { e.preventDefault(); navigate(path); };
  }
</script>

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
      {#if joinAsks > 0}
        <a class="section-action waiting" href="/patches/{slug}/members" onclick={go(`/patches/${slug}/members`)}>{joinAsks} asking to join</a>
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

  a.section-title:hover {
    color: var(--color-text);
    text-decoration: underline;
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
</style>
