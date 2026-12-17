<script>
  /**
   * The patch profile's glimpse of "Lend a hand" (docs/adr/042, and
   * docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md
   * decision 4), for the patch's active members and admins. A visitor has
   * the door in the relationship row (LendAHandDoor) and no section.
   *
   * It says one thing per viewer. Somebody who coordinates and has people
   * waiting on them sees who; everybody else sees where their own
   * volunteering stands, or what the patch takes volunteers for. A patch
   * that takes none has no section.
   */
  import { api } from '../lib/api.js';
  import { volunteeringFromPayload, standing, asksByPerson, peopleCounts } from '../lib/helpVolunteer.js';
  import GlimpseSection from './GlimpseSection.svelte';
  import GlimpseRow from './GlimpseRow.svelte';

  const GLIMPSE_PEOPLE = 2;

  let { slug = '', membershipRole = '', isUnclaimed = false, active = true, onWaiting = () => {} } = $props();

  let inRoom = $derived(!isUnclaimed && (membershipRole === 'member' || membershipRole === 'admin'));

  let volunteering = $state(null);
  let waiting = $state(0);
  let people = $state([]);

  $effect(() => {
    if (slug && active && inRoom) load(slug);
  });

  async function load(asked) {
    volunteering = null;
    waiting = 0;
    onWaiting(0);
    people = [];
    try {
      const data = volunteeringFromPayload(await api(`nodes/${asked}/help/volunteering`));
      if (asked !== slug) return;
      volunteering = data;
      if (!data.viewer.coordinates || data.kinds.length === 0) return;
      const asks = await api(`nodes/${asked}/help/volunteers?status=pending&limit=6`);
      if (asked !== slug) return;
      waiting = peopleCounts(asks?.counts).pending;
      onWaiting(waiting);
      people = asksByPerson(asks?.items || [], data.areas).slice(0, GLIMPSE_PEOPLE);
    } catch {
      // A room that would not open is not announced on the patch's page.
    }
  }

  let base = $derived(`/patches/${slug}/lend-a-hand`);
  let mine = $derived(volunteering?.mine || []);

  function asked(card) {
    const areas = card.rows.map((r) => r.area_name).filter(Boolean).join(', ');
    return areas ? `${card.kind_name} · ${areas}` : card.kind_name;
  }

  function stands(entry) {
    return standing(entry, volunteering.areas)
      .map((row) => (row.name ? `${row.name}, ${row.word.toLowerCase()}` : row.word))
      .join(' · ');
  }

  let action = $derived.by(() => {
    if (waiting > 0) return { label: `${waiting} asking to volunteer`, href: `${base}/volunteers`, waiting: true };
    if (mine.length === 0) return { label: 'Sign up', href: `${base}/volunteer` };
    return null;
  });
</script>

{#if inRoom && volunteering && volunteering.kinds.length > 0}
  <GlimpseSection title="Lend a hand" href={base} {action}>
    {#if waiting > 0}
      {#each people as card (card.key)}
        <GlimpseRow href="{base}/volunteers" title={card.display_name || card.username} detail={asked(card)} />
      {/each}
    {:else if mine.length > 0}
      {#each mine as entry (entry.kind_id)}
        <GlimpseRow href="{base}/volunteer" title={entry.kind_name} detail={stands(entry)} />
      {/each}
    {:else}
      <p class="lt-muted kinds">{volunteering.kinds.map((k) => k.name).join(', ')}</p>
    {/if}
  </GlimpseSection>
{/if}

<style>
  .kinds { font-size: 0.85rem; padding: 0.25rem 0; margin: 0; }
</style>
