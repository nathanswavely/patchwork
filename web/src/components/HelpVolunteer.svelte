<script>
  // "Lend a hand", Volunteer: every kind of help the patch takes volunteers
  // for, as a card each (HelpVolunteerCard), for whoever opened the page
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 4).
  //
  // The yes carries membership, so somebody who is not a member is told so
  // once, above the cards. A banned viewer gets one line and no form: the
  // server refuses the ask, and a form that can only fail is not offered. A
  // moved patch gets one line too, and below it the person's own asks with
  // Pause and Step back, which the server still allows, and no way to ask
  // anew.
  //
  // An ask for a kind that no longer takes them is still the person's, so it
  // gets a card of its own after the open ones, where they can step back.
  import HelpVolunteerCard from './HelpVolunteerCard.svelte';
  import { withMine } from '../lib/helpVolunteer.js';

  let { slug = '', node = null, volunteering, onVolunteering = () => {} } = $props();

  let viewer = $derived(volunteering.viewer);
  let hasMoved = $derived(!!node?.moved_to);

  function mineFor(kindId) {
    return volunteering.mine.find((m) => m.kind_id === kindId) || null;
  }

  // Asks for kinds no longer offered, each shown as a card of its own.
  let closedAsks = $derived(volunteering.mine.filter(
    (m) => m.closed || !volunteering.kinds.some((k) => k.id === m.kind_id),
  ));

  function closedKind(m) {
    return { id: m.kind_id, name: m.kind_name, description: '', guidelines_volunteer: '', questions: [] };
  }

  function saved(kindId, entry) {
    onVolunteering(withMine(volunteering, kindId, entry));
  }
</script>

{#if viewer.banned}
  <p class="lt-muted">You're banned from this patch, so you can't volunteer here.</p>
{:else if hasMoved}
  <p class="lt-muted">This patch has moved.</p>
  {#if volunteering.mine.length > 0}
    <div class="cards">
      {#each volunteering.mine as m (m.kind_id)}
        <HelpVolunteerCard
          {slug}
          kind={volunteering.kinds.find((k) => k.id === m.kind_id) || closedKind(m)}
          areas={volunteering.areas}
          mine={m}
          member={viewer.member}
          moved
          onSaved={(entry) => saved(m.kind_id, entry)}
        />
      {/each}
    </div>
  {/if}
{:else if volunteering.kinds.length === 0 && closedAsks.length === 0}
  <p class="lt-muted">Nothing here yet.</p>
{:else}
  {#if !viewer.member && volunteering.kinds.length > 0}
    <p class="lt-muted note">Once approved, you're a member of {node?.name || 'this patch'}.</p>
  {/if}

  <div class="cards">
    {#each volunteering.kinds as kind (kind.id)}
      <HelpVolunteerCard
        {slug}
        {kind}
        areas={volunteering.areas}
        mine={mineFor(kind.id)}
        member={viewer.member}
        publicMemberList={node?.public_member_list || ''}
        onSaved={(entry) => saved(kind.id, entry)}
      />
    {/each}
    {#each closedAsks as m (m.kind_id)}
      <HelpVolunteerCard
        {slug}
        kind={closedKind(m)}
        areas={volunteering.areas}
        mine={{ ...m, closed: true }}
        member={viewer.member}
        onSaved={(entry) => saved(m.kind_id, entry)}
      />
    {/each}
  </div>
{/if}

<style>
  .note { font-size: 0.9rem; margin: 0 0 0.75rem; }

  .cards {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
</style>
