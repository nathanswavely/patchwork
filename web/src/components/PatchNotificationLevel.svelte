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
      Everything this patch sends, within your notification preferences.
    {:else if level === 'important'}
      Only what matters most: votes decided, deadlines on votes you haven't cast, and rule changes while votes are open.
    {:else}
      Nothing this patch sends to its people.
    {/if}
  </p>
  <p class="lt-muted level-note">
    You're always told what's about you alone: answers to your requests, role changes, or being removed. Applies to the bell and email.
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
