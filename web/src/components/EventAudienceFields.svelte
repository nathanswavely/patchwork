<script>
  import { navigate } from '../stores/router.svelte.js';
  import CoHostPicker from './CoHostPicker.svelte';

  let {
    visibility = $bindable(), coHosts = $bindable(),
    showTierControl, tierOptions, followersMayHaveEvents, canEditRules, hostingPatch,
    submitting, coHostsOffered, coHostsEveryDate = false, canChooseCoHosts, onTierChange,
  } = $props();

  const TIER_LABELS = {
    public: 'Public',
    followers: 'Followers',
    members: 'Members only',
  };
</script>

{#if showTierControl}
  <div class="field">
    <label class="lt-label" for="event-visibility">Who can see this</label>
    <select class="lt-field" id="event-visibility" bind:value={visibility} onchange={onTierChange} disabled={submitting}>
      {#each tierOptions as tier (tier)}
        <option value={tier}>{TIER_LABELS[tier]}</option>
      {/each}
    </select>
    {#if !followersMayHaveEvents}
      <p class="lt-hint image-hint">
        Followers can't see this patch's non-public events. That is set
        at the patch level, under
        {#if canEditRules}<a
          href="/patches/{hostingPatch.slug}/governance/rules/propose"
          onclick={(e) => { e.preventDefault(); navigate(`/patches/${hostingPatch.slug}/governance/rules/propose`); }}
        >Follower Permissions</a>{:else}Follower Permissions{/if}.
      </p>
    {/if}
  </div>
{/if}

<!-- After who can see this, because it depends on it: changing the
     audience shows or hides this field below the select rather than
     moving the form above it. -->
{#if coHostsOffered}
  <div class="field">
    <label class="lt-label" for="co-hosts">Co-hosts</label>
    <CoHostPicker bind:rows={coHosts} hostSlug={hostingPatch.slug} disabled={submitting} />
    {#if coHostsEveryDate}
      <p class="lt-hint image-hint">
        Co-hosts are on every date. A patch you don't run confirms once.
        Can edit lets that patch's admins change one date at a time.
      </p>
    {:else}
      <p class="lt-hint image-hint">
        A patch you don't run confirms before the event shows on its
        calendar. Can edit lets that patch's admins change everything
        here except who can see it.
      </p>
    {/if}
  </div>
{:else if canChooseCoHosts}
  <div class="field">
    <p class="lt-hint image-hint">Co-hosts are for public events.</p>
  </div>
{/if}

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex: 1;
  }

  .image-hint {
    margin: 0.3rem 0 0;
  }
</style>
