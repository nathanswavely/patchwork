<script>
  /**
   * The patch profile's glimpse of "Lend a hand" (docs/adr/042,
   * docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md
   * decision 4, and
   * docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md),
   * for the patch's active members and admins. A visitor has the door in
   * the relationship row (LendAHandDoor) and no section.
   *
   * It leads with what is the viewer's to answer or to wait on: a request
   * they were asked to help with, then a request of their own that is not
   * finished. Under those, somebody who coordinates sees who is asking to
   * volunteer; everybody else sees where their own volunteering stands, or
   * what the patch takes volunteers for. Nothing to say is no section.
   */
  import { api } from '../lib/api.js';
  import { volunteeringFromPayload, standing, asksByPerson, peopleCounts } from '../lib/helpVolunteer.js';
  import { glimpseOfRequests, rowDetail, whoFor } from '../lib/helpRequests.js';
  import GlimpseSection from './GlimpseSection.svelte';
  import GlimpseRow from './GlimpseRow.svelte';

  const GLIMPSE_PEOPLE = 2;

  let {
    slug = '', node = null, membershipRole = '', isUnclaimed = false, active = true, takesRequests = false,
    onWaiting = () => {}, onRequests = () => {},
  } = $props();

  let inRoom = $derived(!isUnclaimed && (membershipRole === 'member' || membershipRole === 'admin'));

  let volunteering = $state(null);
  let waiting = $state(0);
  let people = $state([]);
  // Requests a coordinator has not reviewed yet.
  let toReview = $state(0);
  let newRequests = $state([]);
  // The viewer's own: what they were asked to help with and what they asked for.
  let theirs = $state([]);

  $effect(() => {
    if (slug && active && inRoom) load(slug, takesRequests);
  });

  async function load(asked, asks) {
    volunteering = null;
    waiting = 0;
    onWaiting(0);
    people = [];
    toReview = 0;
    newRequests = [];
    onRequests(0);
    theirs = [];
    try {
      const data = volunteeringFromPayload(await api(`nodes/${asked}/help/volunteering`));
      if (asked !== slug) return;
      volunteering = data;
      // Only a volunteer is put on a request, and only a patch whose members
      // may ask has asks of theirs to show.
      if (asks || data.mine.length > 0) readTheirs(asked);
      if (!data.viewer.coordinates) return;
      readToReview(asked);
      if (data.kinds.length === 0) return;
      const pending = await api(`nodes/${asked}/help/volunteers?status=pending&limit=6`);
      if (asked !== slug) return;
      waiting = peopleCounts(pending?.counts).pending;
      onWaiting(waiting);
      people = asksByPerson(pending?.items || [], data.areas).slice(0, GLIMPSE_PEOPLE);
    } catch {
      // A room that would not open is not announced on the patch's page.
    }
  }

  // The oldest two, with the count the server makes across the whole list.
  async function readToReview(asked) {
    try {
      const data = await api(`nodes/${asked}/help/requests?state=received&limit=2`);
      if (asked !== slug) return;
      newRequests = data?.items || [];
      toReview = data?.counts?.received || 0;
      onRequests(toReview);
    } catch {
      // No count is no line.
    }
  }

  async function readTheirs(asked) {
    try {
      const data = await api(`nodes/${asked}/help/requests/mine`);
      if (asked === slug) theirs = glimpseOfRequests(data, node?.timezone);
    } catch {
      // Their requests are on their own pages; the glimpse goes without.
    }
  }

  let base = $derived(`/patches/${slug}/lend-a-hand`);
  let mine = $derived(volunteering?.mine || []);
  let takesVolunteers = $derived((volunteering?.kinds.length || 0) > 0);

  function asked(card) {
    const areas = card.rows.map((r) => r.area_name).filter(Boolean).join(', ');
    return areas ? `${card.kind_name} · ${areas}` : card.kind_name;
  }

  function requestTitle(item) {
    const who = whoFor(item, node?.name || '');
    return who ? `${item.kind_name} for ${who}` : item.kind_name;
  }

  function stands(entry) {
    return standing(entry, volunteering.areas)
      .map((row) => (row.name ? `${row.name}, ${row.word.toLowerCase()}` : row.word))
      .join(' · ');
  }

  let action = $derived.by(() => {
    if (toReview > 0) return { label: `${toReview} asking for a hand`, href: `${base}/requests`, waiting: true };
    if (waiting > 0) return { label: `${waiting} asking to volunteer`, href: `${base}/volunteers`, waiting: true };
    if (takesVolunteers && mine.length === 0) return { label: 'Sign up', href: `${base}/volunteer` };
    return null;
  });
</script>

{#if inRoom && volunteering && (takesVolunteers || theirs.length > 0 || toReview > 0)}
  <GlimpseSection title="Lend a hand" href={base} {action}>
    {#each theirs as row (row.id)}
      <GlimpseRow href="/patches/{slug}/help/{row.id}" title={row.title} detail={row.detail} />
    {/each}
    {#if toReview > 0}
      {#each newRequests as item (item.id)}
        <GlimpseRow href="/patches/{slug}/help/{item.id}" title={requestTitle(item)} detail={rowDetail(item, node?.timezone)} />
      {/each}
    {:else if waiting > 0}
      {#each people as card (card.key)}
        <GlimpseRow href="{base}/volunteers" title={card.display_name || card.username} detail={asked(card)} />
      {/each}
    {:else if mine.length > 0}
      {#each mine as entry (entry.kind_id)}
        <GlimpseRow href="{base}/volunteer" title={entry.kind_name} detail={stands(entry)} />
      {/each}
    {:else if takesVolunteers && theirs.length === 0}
      <p class="lt-muted kinds">{volunteering.kinds.map((k) => k.name).join(', ')}</p>
    {/if}
  </GlimpseSection>
{/if}

<style>
  .kinds { font-size: 0.85rem; padding: 0.25rem 0; margin: 0; }
</style>
