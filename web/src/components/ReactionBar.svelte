<script>
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { REACTION_EMOJIS } from '../lib/reactions.js';

  // Reactions on a notice or a reply
  // (docs/adr/2026-12-08-a-notice-and-a-reply-take-reactions.md). `path` is
  // the thing's own API path; the server answers each act with the new counts.
  let { path, reactions = [], onchange } = $props();
  let busy = $state(false);

  async function toggle(emoji, mine) {
    busy = true;
    try {
      const data = mine
        ? await api(`${path}/reactions/${encodeURIComponent(emoji)}`, { method: 'DELETE' })
        : await api(`${path}/reactions`, { method: 'POST', body: { emoji } });
      onchange?.(data.reactions || []);
    } catch (e) {
      showToast(e.message || 'Failed to update reaction', 'error');
    } finally {
      busy = false;
    }
  }
</script>

<div class="reaction-bar">
  {#each REACTION_EMOJIS as emoji}
    {@const reaction = reactions.find((r) => r.emoji === emoji)}
    <button type="button" class="lt-chip reaction-btn" aria-pressed={reaction?.me || false}
      disabled={busy} onclick={() => toggle(emoji, reaction?.me)}>
      {emoji}{#if reaction?.count}<span class="reaction-count">{reaction.count}</span>{/if}
    </button>
  {/each}
</div>

<style>
  .reaction-bar { display: flex; gap: 0.25rem; flex-wrap: wrap; }
  .reaction-btn {
    gap: 0.2rem;
    padding: 0.15rem 0.4rem;
    background: var(--color-bg);
    color: var(--color-text);
    font-size: 0.8rem;
  }
  .reaction-btn[aria-pressed="true"] {
    background: color-mix(in srgb, var(--color-primary) 10%, transparent);
    border-color: var(--color-primary);
  }
  .reaction-count { font-size: 0.75rem; font-weight: 500; color: var(--color-text); }
</style>
