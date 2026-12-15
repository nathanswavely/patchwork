<script>
  import { Heart, Wrench, UsersThree } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import {
    findRemoteFollow,
    followRemotePatch,
    unfollowRemotePatch,
  } from '../stores/multiQuilt.svelte.js';

  let { patch, setStanding } = $props();

  let busySlugs = $state(new Set());

  async function toggleFollow(e, patch) {
    e.stopPropagation();
    if (!isLoggedIn()) { navigate('/login'); return; }
    const slug = patch.slug;
    if (busySlugs.has(slug)) return;
    busySlugs = new Set(busySlugs).add(slug);
    const isFollowing = patch.viewer_standing === 'follower';
    try {
      if (isFollowing) {
        await api(`nodes/${slug}/leave`, { method: 'POST' });
        setStanding(slug, undefined);
        showToast(`Unfollowed ${patch.name}`, 'success');
      } else {
        await api(`nodes/${slug}/join`, { method: 'POST', body: { role: 'follower' } });
        setStanding(slug, 'follower');
        showToast(`Following ${patch.name}`, 'success');
      }
      // The rest of the app (the patch shell, the event form) still reads
      // the store.
      await loadMemberships();
    } catch (err) {
      showToast(err.message || 'Something went wrong', 'error');
    } finally {
      const next = new Set(busySlugs);
      next.delete(slug);
      busySlugs = next;
    }
  }

  function goManage(e, patch) {
    e.stopPropagation();
    navigate(`/patches/${patch.slug}/governance`);
  }

  // Follow/unfollow a patch on another quilt — the row lives at home
  // (docs/adr/024), so this works from any browsed quilt.
  let busyRemote = $state(new Set());
  async function toggleRemoteFollow(e, patch) {
    e.stopPropagation();
    if (!isLoggedIn()) { navigate('/login'); return; }
    const key = `${patch._source}:${patch.slug}`;
    if (busyRemote.has(key)) return;
    busyRemote = new Set(busyRemote).add(key);
    try {
      const existing = findRemoteFollow(patch._source, patch.slug);
      if (existing) {
        await unfollowRemotePatch(existing.id);
        showToast(`Unfollowed ${patch.name}`, 'success');
      } else {
        await followRemotePatch({ quiltUrl: patch._source, node: patch });
        showToast(`Following ${patch.name}`, 'success');
      }
    } catch (err) {
      showToast(err.message || 'Something went wrong', 'error');
    } finally {
      const next = new Set(busyRemote);
      next.delete(key);
      busyRemote = next;
    }
  }
</script>

<!-- What the viewer is to this patch, and the one thing they can do about it
     from a card: admin → "Manage", member → "Member", anyone else → the
     follow heart. A labelled chip in the tile's corner — labelled because
     the ladder these three name (follower → member → admin) is the pattern
     a reader is here to learn, and an unlabelled wrench teaches nobody
     what an admin is. -->
{#snippet relationship(patch)}
  {#if patch._source}
    {@const remoteFollowing = !!findRemoteFollow(patch._source, patch.slug)}
    <button
      class="card-corner card-follow-btn"
      class:following={remoteFollowing}
      onclick={(e) => toggleRemoteFollow(e, patch)}
      disabled={busyRemote.has(`${patch._source}:${patch.slug}`)}
      title={remoteFollowing ? 'Unfollow' : 'Follow'}
      aria-pressed={remoteFollowing}
    >
      <Heart size={14} weight={remoteFollowing ? 'fill' : 'duotone'} />
      <span>{remoteFollowing ? 'Following' : 'Follow'}</span>
    </button>
  {:else if patch.viewer_standing === 'admin'}
    <button class="card-corner card-manage-chip" onclick={(e) => goManage(e, patch)} title="You manage this patch">
      <Wrench size={14} weight="duotone" />
      <span>Manage</span>
    </button>
  {:else if patch.viewer_standing === 'member'}
    <span class="card-corner card-member-chip" title="You're a member of this patch">
      <UsersThree size={14} weight="duotone" />
      <span>Member</span>
    </span>
  {:else if patch.viewer_standing === 'pending'}
    <span class="card-corner card-requested-chip" title="Your membership request is waiting on this patch's admins">
      <UsersThree size={14} weight="duotone" />
      <span>Requested</span>
    </span>
  {:else}
    {@const following = patch.viewer_standing === 'follower'}
    <button
      class="card-corner card-follow-btn"
      class:following
      onclick={(e) => toggleFollow(e, patch)}
      disabled={busySlugs.has(patch.slug)}
      title={following ? 'Unfollow' : 'Follow'}
      aria-pressed={following}
    >
      <Heart size={14} weight={following ? 'fill' : 'duotone'} />
      <span>{following ? 'Following' : 'Follow'}</span>
    </button>
  {/if}
{/snippet}

{@render relationship(patch)}

<style>
  .card-corner {
    position: absolute;
    top: 8px;
    right: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    border: none;
    background: var(--color-glass);
    color: var(--color-text);
  }

  .card-manage-chip,
  .card-member-chip,
  .card-requested-chip,
  .card-follow-btn {
    gap: 4px;
    padding: 5px 10px;
    border-radius: 999px;
    font-size: 0.7rem;
    font-weight: 700;
    font-family: inherit;
  }

  .card-manage-chip,
  .card-follow-btn {
    cursor: pointer;
    transition: color 150ms ease;
  }

  .card-manage-chip:hover {
    color: var(--color-primary);
  }

  .card-follow-btn:hover,
  .card-follow-btn.following {
    color: var(--color-error);
  }

  .card-follow-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  /* A request nobody has answered: stated, not offered. Muted and italic
     so it reads as a state beside the chips that report standing. */
  .card-requested-chip {
    color: var(--color-text-muted);
    font-style: italic;
  }
</style>
