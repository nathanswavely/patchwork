<script>
  // "Lend a hand": where a person asks to volunteer and where coordinators
  // answer them (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
  // decision 4).
  //
  // A shell. Its sections are the entries of lib/helpSections.js, each a
  // sub-tab at /patches/:slug/lend-a-hand/:id. Anyone signed in who can open
  // the patch reaches it: a member from the workspace tab, anybody else from
  // the door on the patch's page.
  //
  // One read, GET nodes/{slug}/help/volunteering, answers for every section,
  // and its `viewer.coordinates` is how the page learns whether to show the
  // coordinators' section. It never asks the admins' setup read
  // (nodes/{slug}/help) to find out: everyone else gets a 404 from that.
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { ltTabs } from '../lib/lt.js';
  import { getParams, navigate, replaceRoute } from '../stores/router.svelte.js';
  import { helpSections } from '../lib/helpSections.js';
  import { volunteeringFromPayload } from '../lib/helpVolunteer.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  // null until the read for this slug lands.
  let volunteering = $state(null);
  let failed = $state(false);
  let loadedFor = '';

  $effect(() => {
    if (!slug || slug === loadedFor) return;
    loadedFor = slug;
    // Another patch: nothing from the last one may stand, the coordinators'
    // section least of all.
    volunteering = null;
    failed = false;
    load(slug);
  });

  async function load(asked) {
    try {
      const data = volunteeringFromPayload(await api(`nodes/${asked}/help/volunteering`));
      if (asked === slug) volunteering = data;
    } catch {
      if (asked === slug) failed = true;
    }
  }

  function onVolunteering(next) {
    volunteering = next;
  }

  let coordinates = $derived(volunteering?.viewer.coordinates === true);

  // Approved for something: the only people a coordinator can put on a request.
  let volunteers = $derived(
    volunteering?.viewer.member === true &&
      (volunteering.mine || []).some((m) => (m.areas || []).some((a) => a.status === 'active'))
  );

  let sections = $derived(
    volunteering
      ? helpSections.filter((s) => (!s.forCoordinators || coordinates) && (!s.forVolunteers || volunteers))
      : []
  );

  let requested = $derived(getParams().section || '');
  let active = $derived(sections.find((s) => s.id === requested) || null);

  // The bare path, or a section this viewer does not have, lands on the
  // first one they do, once the read has said which those are.
  $effect(() => {
    if (patch.value.loading || sections.length === 0) return;
    if (!active) replaceRoute(`/patches/${slug}/lend-a-hand/${sections[0].id}`);
  });

  function pick(id) {
    navigate(`/patches/${slug}/lend-a-hand/${id}`);
  }
</script>

<div class="lt-fade-in">
  {#if failed}
    <p class="lt-error-text">Could not load this.</p>
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { failed = false; load(slug); }}>Try again</button>
  {:else if !volunteering}
    <p class="lt-muted">Loading...</p>
  {:else}
    {#if sections.length > 1}
      <div class="lt-tabs tabs" role="tablist" aria-label="Lend a hand" use:ltTabs={{ onSelect: (t) => pick(t.dataset.value) }}>
        {#each sections as section (section.id)}
          <button role="tab" class="lt-tab" data-value={section.id} aria-selected={active?.id === section.id}>
            {section.label}
          </button>
        {/each}
      </div>
    {/if}

    {#if active}
      {@const Section = active.component}
      {#key slug}
        <Section {slug} {node} {volunteering} {onVolunteering} />
      {/key}
    {/if}
  {/if}
</div>

<style>
  .tabs { margin-bottom: 0.75rem; }
</style>
