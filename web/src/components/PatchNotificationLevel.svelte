<script>
  /**
   * A person's own notification setting for one patch (issue #557):
   * everything, important only, nothing. It is the third layer and only
   * ever subtracts: the patch's admins choose what the patch sends, the
   * person's account-wide preferences choose per type and channel, and
   * this quiets one patch without leaving it.
   *
   * Saved on choice, like the toggles on the preferences page. The page
   * owns nothing: the component reads the level for `slug` and writes it.
   */
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import SegmentedControl from './SegmentedControl.svelte';

  let { slug = '', patchName = '', onchange = () => {} } = $props();

  const OPTIONS = [
    { value: 'everything', label: 'Everything' },
    { value: 'important', label: 'Important only' },
    { value: 'nothing', label: 'Nothing' },
  ];

  let level = $state('everything');
  let loading = $state(true);
  let failed = $state(false);

  $effect(() => {
    if (slug) load(slug);
  });

  async function load(s) {
    loading = true;
    failed = false;
    try {
      const data = await api(`nodes/${s}/notification-level`);
      level = data.level || 'everything';
    } catch (e) {
      failed = true;
    } finally {
      loading = false;
    }
  }

  async function choose(next) {
    if (next === level) return;
    const before = level;
    level = next;
    try {
      await api(`nodes/${slug}/notification-level`, { method: 'PUT', body: { level: next } });
      onchange(next);
    } catch (e) {
      level = before;
      showToast(e.message || 'Could not save', 'error');
    }
  }
</script>

{#if loading}
  <p class="lt-muted">Loading...</p>
{:else if failed}
  <p class="lt-error-text">Could not load your setting for this patch.</p>
{:else}
  <SegmentedControl
    options={OPTIONS}
    value={level}
    label="Notifications from {patchName || 'this patch'}"
    onchange={choose}
  />
  <p class="level-says">
    {#if level === 'everything'}
      You hear everything this patch sends that your notification preferences allow.
    {:else if level === 'important'}
      You hear only what matters most here: a vote decided, a deadline on a vote you have not cast, a change to the rules while votes are open.
    {:else}
      You hear nothing this patch sends to its people.
    {/if}
  </p>
  <p class="lt-muted level-note">
    Whatever you choose, you are still told what is about you alone: an answer to a request you made, a change to your role, or being removed. This covers the bell and email.
  </p>
{/if}

<style>
  .level-says {
    margin-top: 0.75rem;
    font-size: 0.9rem;
  }

  .level-note {
    margin-top: 0.5rem;
    font-size: 0.82rem;
  }
</style>
