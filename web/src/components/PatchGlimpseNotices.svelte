<script>
  /**
   * The patch profile's glimpse of the noticeboard (docs/adr/042: one
   * glimpse per room, and the heading is the door). The noticeboard is the
   * room's, so this is asked for and drawn only for the patch's active
   * members and admins (docs/adr/081); the server holds that line either
   * way, and anybody else gets nothing here, not an empty section.
   *
   * Two notices, the pinned ones first as the list sends them. A notice by
   * somebody the reader has blocked comes back with its text withheld and
   * is left out of a glimpse.
   */
  import { api } from '../lib/api.js';
  import { formatRelative } from '../lib/datetime.js';
  import GlimpseSection from './GlimpseSection.svelte';
  import GlimpseRow from './GlimpseRow.svelte';

  const GLIMPSE_NOTICES = 2;

  let { slug = '', membershipRole = '', isUnclaimed = false, active = true } = $props();

  let inRoom = $derived(!isUnclaimed && (membershipRole === 'member' || membershipRole === 'admin'));

  let notices = $state([]);
  let mayPost = $state(false);
  let loaded = $state(false);

  $effect(() => {
    if (slug && active && inRoom) load(slug);
  });

  async function load(asked) {
    loaded = false;
    try {
      const data = await api(`nodes/${asked}/notices?limit=${GLIMPSE_NOTICES}`);
      if (asked !== slug) return;
      notices = (data?.items || []).filter((n) => !n.hidden_by_block).slice(0, GLIMPSE_NOTICES);
      mayPost = data?.may_post === true;
      loaded = true;
    } catch {
      // A room that would not open is not announced on the patch's page.
    }
  }

  function byline(notice) {
    const who = notice.author_patch_name || notice.author_display_name || notice.author_username;
    return `${who}, ${formatRelative(notice.created_at)}`;
  }
</script>

{#if inRoom && loaded}
  <GlimpseSection
    title="Noticeboard"
    href="/patches/{slug}/noticeboard"
    action={mayPost ? { label: 'New notice', href: `/patches/${slug}/noticeboard/new` } : null}
  >
    {#each notices as notice (notice.id)}
      <GlimpseRow href="/patches/{slug}/noticeboard/{notice.id}" title={notice.title} detail={byline(notice)} />
    {:else}
      <p class="lt-muted empty">Nothing posted yet.</p>
    {/each}
  </GlimpseSection>
{/if}

<style>
  .empty { font-size: 0.85rem; padding: 0.25rem 0; margin: 0; }
</style>
