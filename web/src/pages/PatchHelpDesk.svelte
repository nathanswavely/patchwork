<script>
  // "Lend a hand": the workspace page where volunteers and coordinators work
  // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
  //
  // A shell and nothing else. Its sections are the entries of
  // lib/helpSections.js, each a sub-tab at /patches/:slug/lend-a-hand/:id,
  // and each slice of help requests adds its own there rather than here.
  // While the registry is empty this page shows nothing and no tab leads to
  // it.
  //
  // The page is the room's: an active admin or member of the patch, as for
  // the noticeboard (workspaceTabs). A section marked forCoordinators is
  // shown only to someone the patch's help setup answers, which is its
  // admins and the coordinators of its kinds; everyone else gets a 404 from
  // that read, so it is asked only when such a section exists.
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { ltTabs } from '../lib/lt.js';
  import { getParams, navigate, replaceRoute } from '../stores/router.svelte.js';
  import { helpSections } from '../lib/helpSections.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);
  let role = $derived(patch.value.membershipRole);
  let inRoom = $derived(role === 'member' || role === 'admin');

  // null until asked; true for the patch's admins and its coordinators.
  let coordinates = $state(null);
  let wantsCoordinators = helpSections.some((s) => s.forCoordinators);

  $effect(() => {
    if (!slug || !inRoom || !wantsCoordinators) return;
    const asked = slug;
    api(`nodes/${asked}/help`)
      .then(() => { if (asked === slug) coordinates = true; })
      .catch(() => { if (asked === slug) coordinates = false; });
  });

  let sections = $derived(
    inRoom ? helpSections.filter((s) => !s.forCoordinators || coordinates === true) : []
  );

  let requested = $derived(getParams().section || '');
  let active = $derived(sections.find((s) => s.id === requested) || null);

  // The bare path, or a section this viewer does not have, lands on the
  // first one they do. Wait for the coordinator answer when it matters, so a
  // coordinator's link to their own section is not turned away first.
  $effect(() => {
    if (patch.value.loading || sections.length === 0) return;
    if (wantsCoordinators && inRoom && coordinates === null) return;
    if (!active) replaceRoute(`/patches/${slug}/lend-a-hand/${sections[0].id}`);
  });

  function pick(id) {
    navigate(`/patches/${slug}/lend-a-hand/${id}`);
  }
</script>

{#if sections.length > 0}
  <div class="lt-fade-in">
    <div class="page-header">
      <h1>Lend a hand</h1>
    </div>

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
      <Section {slug} {node} />
    {/if}
  </div>
{/if}

<style>
  .tabs { margin-bottom: 0.75rem; }
</style>
