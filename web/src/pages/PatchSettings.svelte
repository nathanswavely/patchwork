<script>
  import { getContext } from 'svelte';
  import { getPath, navigate, replaceRoute } from '../stores/router.svelte.js';
  import { patchSettingsSections } from '../lib/patchWorkspace.js';
  import { isNarrow } from '../stores/viewport.svelte.js';
  import SettingsShell from '../components/SettingsShell.svelte';
  import PatchSettingsInfo from './PatchSettingsInfo.svelte';
  import PatchSettingsAppearance from './PatchSettingsAppearance.svelte';
  import PatchSettingsMembers from './PatchSettingsMembers.svelte';
  import PatchSettingsDanger from './PatchSettingsDanger.svelte';
  import PatchSettingsNotifications from './PatchSettingsNotifications.svelte';
  import PatchSettingsNoticeboard from './PatchSettingsNoticeboard.svelte';
  import PatchSettingsHelp from './PatchSettingsHelp.svelte';
  import PatchSettingsSources from './PatchSettingsSources.svelte';
  import PatchSettingsVerification from './PatchSettingsVerification.svelte';
  import PatchSettingsIntro from './PatchSettingsIntro.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let isAdmin = $derived(patch.value.isAdmin);
  let isUnclaimed = $derived(patch.value.isUnclaimed);
  let viewerTrusted = $derived(patch.value.viewerTrusted === true);
  let node = $derived(patch.value.node);

  // A trusted contributor whose grant reaches this unclaimed patch may
  // manage its event sources (docs/adr/2026-09-18-trust-has-a-scope-and-a-
  // suggestion-carries-its-calendar, decision 5) without being this patch's
  // admin — there are none, it is unclaimed — or the instance admin. They
  // get exactly one section rather than the admin's full sidebar: the rest
  // of Patch Settings is still an admin-only room.
  let sourcesOnly = $derived(!isAdmin && isUnclaimed && viewerTrusted);
  let canViewSettings = $derived(isAdmin || sourcesOnly);

  // `isAdmin` answers two different questions with one word: the node
  // payload sets it for this patch's own admins and, separately, for any
  // instance admin (nodes.go, matching the write-side authz — an instance
  // admin really can edit any patch). So Settings opens either way, and
  // opened silently: nothing on the page said which of the two you were,
  // and someone who merely follows a patch can find themselves reading its
  // settings with no sign that it is the instance role doing it. Say so.
  // It changes nothing about what is permitted — it names whose authority
  // is being used, which is the part the page was leaving out.
  let asInstanceAdmin = $derived(isAdmin && patch.value.membershipRole !== 'admin');

  let currentPath = $derived(getPath());

  // Section subset depends on claim state: unclaimed patches drop Members and
  // Notifications and gain Verification (docs/adr/030). patchSettingsSections
  // owns that decision. A sources-only trusted contributor gets a sidebar of
  // one, since every other section is still this patch's admin's business.
  // A trusted contributor also gets Intro, where the one thing their
  // grant reaches is entering the owner's address
  // (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md,
  // decision 2); sending stays the instance admin's.
  let sectionDefs = $derived(
    sourcesOnly
      ? [{ id: 'sources', label: 'Event Sources' }, { id: 'intro', label: 'Intro' }]
      : patchSettingsSections({ isUnclaimed })
  );
  let sections = $derived(
    sectionDefs.map((s) => ({ label: s.label, href: `/patches/${slug}/settings/${s.id}` }))
  );

  let activePage = $derived.by(() => {
    if (currentPath.endsWith('/appearance')) return 'appearance';
    if (currentPath.endsWith('/members')) return 'members';
    if (currentPath.endsWith('/sources')) return 'sources';
    if (currentPath.endsWith('/notifications')) return 'notifications';
    if (currentPath.endsWith('/noticeboard')) return 'noticeboard';
    if (currentPath.endsWith('/help')) return 'help';
    if (currentPath.includes('/settings/help/')) return 'help';
    if (currentPath.endsWith('/verification')) return 'verification';
    if (currentPath.endsWith('/intro')) return 'intro';
    if (currentPath.endsWith('/danger')) return 'danger';
    return 'info';
  });

  // Default landing section: /info for an admin, the one section a
  // sources-only trusted contributor actually has.
  let defaultSection = $derived(sourcesOnly ? 'sources' : 'info');

  // On a narrow screen the bare /settings path is the list of sections and
  // the shell drills down from it. A sources-only contributor has one
  // section, and a list of one is a step with nothing to choose, so they
  // keep landing on it directly.
  let indexHref = $derived(sourcesOnly ? null : `/patches/${slug}/settings`);

  // Default to the landing section at the bare /settings path, and steer
  // away from any section that doesn't apply to this patch's claim state or
  // this viewer's standing — a stale link or a status change shouldn't
  // strand someone on a section that isn't in the sidebar (e.g. /members on
  // an unclaimed patch, /verification on a claimed one, /info for a
  // sources-only trusted contributor). Wait for the patch to load so the
  // redirect reads the real state.
  $effect(() => {
    if (patch.value.loading) return;
    if (currentPath === `/patches/${slug}/settings` || currentPath === `/patches/${slug}/settings/`) {
      if (indexHref && isNarrow()) return;
      replaceRoute(`/patches/${slug}/settings/${defaultSection}`);
      return;
    }
    const valid = new Set(sectionDefs.map((s) => s.id));
    if (!valid.has(activePage)) {
      replaceRoute(`/patches/${slug}/settings/${defaultSection}`);
    }
  });
</script>

{#if !canViewSettings}
  <p class="lt-muted">You do not have permission to view settings.</p>
{:else}
  <!-- On a phone, said once where Patch Settings opens rather than above
       every section; the drill-down passes through the list to get there.
       A wide screen has no list page, so it stays on every section. -->
  {#if asInstanceAdmin && (!isNarrow() || currentPath === indexHref || currentPath === `${indexHref}/`)}
    <p class="instance-admin-note">
      You are here as an admin of this quilt, not as an admin of this patch.
      Changes you save are this patch's.
    </p>
  {/if}
  <SettingsShell title="Patch Settings" {sections} {indexHref}>
    {#if sourcesOnly && activePage === 'intro'}
      <PatchSettingsIntro />
    {:else if sourcesOnly}
      <!-- Sources for anything else activePage resolved to: a trusted
           contributor with no patch-admin standing gets exactly these two
           sections, and the redirect effect above only runs after this
           first render. -->
      <PatchSettingsSources />
    {:else if activePage === 'info'}
      <PatchSettingsInfo />
    {:else if activePage === 'appearance'}
      <PatchSettingsAppearance />
    {:else if activePage === 'members'}
      <PatchSettingsMembers />
    {:else if activePage === 'sources'}
      <PatchSettingsSources />
    {:else if activePage === 'notifications'}
      <PatchSettingsNotifications />
    {:else if activePage === 'noticeboard'}
      <PatchSettingsNoticeboard />
    {:else if activePage === 'help'}
      <PatchSettingsHelp />
    {:else if activePage === 'verification'}
      <PatchSettingsVerification />
    {:else if activePage === 'intro'}
      <PatchSettingsIntro />
    {:else if activePage === 'danger'}
      <PatchSettingsDanger />
    {/if}
  </SettingsShell>
{/if}

<style>
  /* Sits above the settings shell rather than inside a section, because it
     is about the whole page: every section below is being edited under this
     authority, not just the first one. */
  .instance-admin-note {
    margin: 0 0 1rem;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--color-border);
    border-left: 3px solid var(--color-accent);
    border-radius: 4px;
    background: var(--color-surface);
    color: var(--color-text-muted);
    font-size: 0.85rem;
  }
</style>
