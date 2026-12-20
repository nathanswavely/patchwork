<script>
  import PersonName from './PersonName.svelte';
  import { REACTION_EMOJIS } from '../lib/reactions.js';
  import { api } from '../lib/api.js';
  import MarkdownRenderer from './MarkdownRenderer.svelte';
  import MentionField from './MentionField.svelte';
  import { showToast } from '../stores/toast.svelte.js';
  import { getUser } from '../stores/auth.svelte.js';
  import BlockButton from './BlockButton.svelte';
  import ReportButton from './ReportButton.svelte';
  import HiddenByBlock from './HiddenByBlock.svelte';

  // `oncount` hears how many comments the thread holds each time it loads,
  // so a badge counting them moves when somebody posts or deletes (#368).
  // `slug` is the proposal's patch: the composer offers that patch's members
  // after an "@" (MentionField). Without it the fields are plain textareas.
  // `publicThread` is true where this thread is published: the patch's
  // record is public and the proposal is not a removal. There a comment's
  // author and whoever it mentions are named to every reader, and the
  // composer says so before anything is posted. The server draws the same
  // line (commentReader in internal/handler/mentions.go).
  // `focusId` is a comment to scroll to once the thread has loaded (the
  // "Reason" link on a reject).
  let { proposalId = '', slug = '', isMember = false, isAdmin = false, publicThread = false, oncount = undefined, focusId = null } = $props();

  let comments = $state([]);
  let loading = $state(true);
  let error = $state('');
  let newComment = $state('');
  let submitting = $state(false);
  let replyingTo = $state(null);
  let replyText = $state('');
  let editingId = $state(null);
  let editText = $state('');
  // Two-step delete: first click arms the confirm, second click deletes.
  let deletingId = $state(null);

  // Ownership is read off `author_id`, which every comment carries. The
  // thread used to gate Edit and Delete on an `is_mine` the server never
  // sends, so an author could neither edit nor delete their own comment
  // (#366). The server decides either way: PATCH is author-only, DELETE is
  // the author, a patch admin or an instance admin.
  let viewer = $derived(getUser());
  function isMine(c) {
    return !!viewer?.id && !!c?.author_id && c.author_id === viewer.id;
  }

  function countComments(list) {
    return (list || []).reduce((n, c) => n + 1 + countComments(c.replies), 0);
  }


  $effect(() => {
    if (proposalId) {
      loadComments();
    }
  });

  $effect(() => {
    if (focusId && !loading && comments.length > 0) {
      queueMicrotask(() => document.getElementById(`comment-${focusId}`)?.scrollIntoView({ block: 'center' }));
    }
  });

  // Deleting a reason removes the comment and nothing else: the reject it
  // explained stays counted, and the confirm says so.
  function reasonNote(c) {
    return isMine(c) ? 'Your reject stays until you change your vote.' : 'Their reject stays.';
  }

  async function loadComments() {
    loading = true;
    error = '';
    try {
      const res = await api(`proposals/${proposalId}/comments`);
      comments = res.items || [];
      oncount?.(countComments(comments));
    } catch (e) {
      error = e.message || 'Failed to load comments';
      comments = [];
    } finally {
      loading = false;
    }
  }

  async function postComment() {
    if (!newComment.trim()) return;
    submitting = true;
    try {
      await api(`proposals/${proposalId}/comments`, {
        method: 'POST',
        body: { body: newComment.trim() },
      });
      newComment = '';
      await loadComments();
      showToast('Comment posted', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to post comment', 'error');
    } finally {
      submitting = false;
    }
  }

  async function postReply(parentId) {
    if (!replyText.trim()) return;
    submitting = true;
    try {
      await api(`proposals/${proposalId}/comments`, {
        method: 'POST',
        body: { body: replyText.trim(), parent_id: parentId },
      });
      replyText = '';
      replyingTo = null;
      await loadComments();
      showToast('Reply posted', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to post reply', 'error');
    } finally {
      submitting = false;
    }
  }

  async function saveEdit(commentId) {
    if (!editText.trim()) return;
    submitting = true;
    try {
      await api(`comments/${commentId}`, {
        method: 'PATCH',
        body: { body: editText.trim() },
      });
      editingId = null;
      editText = '';
      await loadComments();
      showToast('Comment updated', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to update comment', 'error');
    } finally {
      submitting = false;
    }
  }

  async function deleteComment(commentId) {
    if (deletingId !== commentId) {
      deletingId = commentId;
      return;
    }
    submitting = true;
    try {
      await api(`comments/${commentId}`, { method: 'DELETE' });
      deletingId = null;
      await loadComments();
      showToast('Comment deleted', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to delete comment', 'error');
    } finally {
      submitting = false;
    }
  }

  async function toggleReaction(commentId, emoji, alreadyReacted) {
    try {
      if (alreadyReacted) {
        await api(`comments/${commentId}/reactions/${encodeURIComponent(emoji)}`, {
          method: 'DELETE',
        });
      } else {
        await api(`comments/${commentId}/reactions`, {
          method: 'POST',
          body: { emoji },
        });
      }
      await loadComments();
    } catch (e) {
      showToast(e.message || 'Failed to update reaction', 'error');
    }
  }

  function timeAgo(dateStr) {
    if (!dateStr) return '';
    const now = Date.now();
    const then = new Date(dateStr).getTime();
    const diff = now - then;
    const mins = Math.floor(diff / 60000);
    if (mins < 1) return 'just now';
    if (mins < 60) return `${mins} minute${mins > 1 ? 's' : ''} ago`;
    const hours = Math.floor(mins / 60);
    if (hours < 24) return `${hours} hour${hours > 1 ? 's' : ''} ago`;
    const days = Math.floor(hours / 24);
    if (days < 30) return `${days} day${days > 1 ? 's' : ''} ago`;
    const months = Math.floor(days / 30);
    return `${months} month${months > 1 ? 's' : ''} ago`;
  }

  function startEdit(comment) {
    editingId = comment.id;
    editText = comment.body;
  }

  function startReply(commentId) {
    replyingTo = commentId;
    replyText = '';
  }
</script>

<!-- The reply box opens under whichever comment's Reply was pressed
     (`openOn`) and posts to `parentId`. They differ on a reply to a reply:
     the thread draws three levels, so answering one joins its parent's
     replies rather than making a fourth level nothing would show. -->
{#snippet publicNote()}
  {#if publicThread}
    <p class="public-note lt-muted">This proposal is public. Anyone can see your name and who you mention.</p>
  {/if}
{/snippet}

{#snippet replyForm(openOn, parentId)}
  {#if replyingTo === openOn}
    <div class="reply-form">
      <MentionField bind:value={replyText} {slug} rows={2} placeholder="Write a reply..." disabled={submitting} />
      {@render publicNote()}
      <div class="reply-form-actions">
        <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => postReply(parentId)} disabled={submitting || !replyText.trim()}>Reply</button>
        <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { replyingTo = null; replyText = ''; }}>Cancel</button>
      </div>
    </div>
  {/if}
{/snippet}

<div class="comment-thread">
  {#if loading}
    <p class="lt-muted">Loading comments...</p>
  {:else if error}
    <p class="lt-error-text">{error}</p>
  {:else}
    {#if comments.length === 0}
      <p class="lt-muted">No comments yet.</p>
    {/if}

    {#each comments as comment}
      <div class="comment-card" id="comment-{comment.id}">
        {#if comment.hidden_by_block}
          <HiddenByBlock username={comment.author_username} name={comment.author_name} />
          <!-- An admin who blocked the author keeps the delete tool, never the
               text (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md,
               decisions 3 and 9). -->
          {#if isAdmin}
            <div class="comment-footer">
              <div class="comment-actions">
                <button class="action-link danger" onclick={() => deleteComment(comment.id)} disabled={submitting}>
                  {deletingId === comment.id ? 'Confirm delete?' : 'Delete'}
                </button>
                {#if deletingId === comment.id && comment.vote_reason}<span class="delete-note lt-muted">{reasonNote(comment)}</span>{/if}
                <ReportButton entityType="comment" entityId={comment.id} entityName="this comment" />
              </div>
            </div>
          {/if}
        {:else}
        <div class="comment-header">
          <span class="comment-author"><PersonName name={comment.author_name} username={comment.author_username} patchName={comment.author_patch_name} fallback="Anonymous" /></span>
          <span class="comment-time">{timeAgo(comment.created_at)}</span>
          {#if comment.vote_reason}<span class="comment-tag">Reason for rejecting</span>{/if}
        </div>

        {#if editingId === comment.id}
          <div class="comment-edit">
            <MentionField bind:value={editText} {slug} rows={3} disabled={submitting} />
            <div class="comment-edit-actions">
              <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => saveEdit(comment.id)} disabled={submitting}>Save</button>
              <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { editingId = null; editText = ''; }}>Cancel</button>
            </div>
          </div>
        {:else}
          <div class="comment-body">
            <MarkdownRenderer content={comment.body} mentions={comment.mentions} unnamed={comment.unnamed_mentions} />
          </div>
        {/if}

        <div class="comment-footer">
          <div class="reaction-bar">
            {#each REACTION_EMOJIS as emoji}
              {@const reaction = (comment.reactions || []).find(r => r.emoji === emoji)}
              {@const count = reaction?.count || 0}
              {@const me = reaction?.me || false}
              {#if count > 0 || isMember}
                <button
                  class="lt-chip reaction-btn"
                  aria-pressed={me}
                  onclick={() => toggleReaction(comment.id, emoji, me)}
                  disabled={!isMember}
                >
                  {emoji}{#if count > 0}<span class="reaction-count">{count}</span>{/if}
                </button>
              {/if}
            {/each}
          </div>
          <div class="comment-actions">
            {#if isMember}
              <button class="action-link" onclick={() => startReply(comment.id)}>Reply</button>
            {/if}
            {#if isMine(comment)}
              <button class="action-link" onclick={() => startEdit(comment)}>Edit</button>
            {/if}
            {#if isMine(comment) || isAdmin}
              <button class="action-link danger" onclick={() => deleteComment(comment.id)} disabled={submitting}>
                {deletingId === comment.id ? 'Confirm delete?' : 'Delete'}
              </button>
              {#if deletingId === comment.id && comment.vote_reason}<span class="delete-note lt-muted">{reasonNote(comment)}</span>{/if}
            {/if}
            {#if !isMine(comment)}
              <ReportButton entityType="comment" entityId={comment.id} entityName="this comment" />
            {/if}
            {#if !isMine(comment) && comment.author_username}
              <BlockButton userId={comment.author_id} name={comment.author_name} onBlocked={loadComments} />
            {/if}
          </div>
        </div>

        {@render replyForm(comment.id, comment.id)}
        {/if}

        {#if comment.replies && comment.replies.length > 0}
          {#each comment.replies as reply, depth}
            {@const nestLevel = Math.min(depth, 2)}
            <div class="reply-card" id="comment-{reply.id}" style="margin-left: {Math.min(1.5, 1.5)}rem;">
              {#if reply.hidden_by_block}
                <HiddenByBlock username={reply.author_username} name={reply.author_name} />
                {#if isAdmin}
                  <div class="comment-footer">
                    <div class="comment-actions">
                      <button class="action-link danger" onclick={() => deleteComment(reply.id)} disabled={submitting}>
                        {deletingId === reply.id ? 'Confirm delete?' : 'Delete'}
                      </button>
                      {#if deletingId === reply.id && reply.vote_reason}<span class="delete-note lt-muted">{reasonNote(reply)}</span>{/if}
                      <ReportButton entityType="comment" entityId={reply.id} entityName="this comment" />
                    </div>
                  </div>
                {/if}
              {:else}
              <div class="comment-header">
                <span class="comment-author"><PersonName name={reply.author_name} username={reply.author_username} patchName={reply.author_patch_name} fallback="Anonymous" /></span>
                <span class="comment-time">{timeAgo(reply.created_at)}</span>
                {#if reply.vote_reason}<span class="comment-tag">Reason for rejecting</span>{/if}
              </div>

              {#if editingId === reply.id}
                <div class="comment-edit">
                  <MentionField bind:value={editText} {slug} rows={2} disabled={submitting} />
                  <div class="comment-edit-actions">
                    <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => saveEdit(reply.id)} disabled={submitting}>Save</button>
                    <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { editingId = null; editText = ''; }}>Cancel</button>
                  </div>
                </div>
              {:else}
                <div class="comment-body">
                  <MarkdownRenderer content={reply.body} mentions={reply.mentions} unnamed={reply.unnamed_mentions} />
                </div>
              {/if}

              <div class="comment-footer">
                <div class="reaction-bar">
                  {#each REACTION_EMOJIS as emoji}
                    {@const reaction = (reply.reactions || []).find(r => r.emoji === emoji)}
                    {@const count = reaction?.count || 0}
                    {@const me = reaction?.me || false}
                    {#if count > 0 || isMember}
                      <button
                        class="lt-chip reaction-btn"
                        aria-pressed={me}
                        onclick={() => toggleReaction(reply.id, emoji, me)}
                        disabled={!isMember}
                      >
                        {emoji}{#if count > 0}<span class="reaction-count">{count}</span>{/if}
                      </button>
                    {/if}
                  {/each}
                </div>
                <div class="comment-actions">
                  {#if isMember}
                    <button class="action-link" onclick={() => startReply(reply.id)}>Reply</button>
                  {/if}
                  {#if isMine(reply) || isAdmin}
                    <button class="action-link danger" onclick={() => deleteComment(reply.id)} disabled={submitting}>
                      {deletingId === reply.id ? 'Confirm delete?' : 'Delete'}
                    </button>
                    {#if deletingId === reply.id && reply.vote_reason}<span class="delete-note lt-muted">{reasonNote(reply)}</span>{/if}
                  {/if}
                  {#if isMine(reply)}
                    <button class="action-link" onclick={() => startEdit(reply)}>Edit</button>
                  {/if}
                  {#if !isMine(reply)}
                    <ReportButton entityType="comment" entityId={reply.id} entityName="this comment" />
                  {/if}
                  {#if !isMine(reply) && reply.author_username}
                    <BlockButton userId={reply.author_id} name={reply.author_name} onBlocked={loadComments} />
                  {/if}
                </div>
              </div>

              {@render replyForm(reply.id, reply.id)}
              {/if}

              {#if reply.replies && reply.replies.length > 0}
                {#each reply.replies as nestedReply}
                  <div class="reply-card" id="comment-{nestedReply.id}" style="margin-left: 1.5rem;">
                    {#if nestedReply.hidden_by_block}
                      <HiddenByBlock username={nestedReply.author_username} name={nestedReply.author_name} />
                    {:else}
                    <div class="comment-header">
                      <span class="comment-author"><PersonName name={nestedReply.author_name} username={nestedReply.author_username} patchName={nestedReply.author_patch_name} fallback="Anonymous" /></span>
                      <span class="comment-time">{timeAgo(nestedReply.created_at)}</span>
                    </div>
                    {#if editingId === nestedReply.id}
                      <div class="comment-edit">
                        <MentionField bind:value={editText} {slug} rows={2} disabled={submitting} />
                        <div class="comment-edit-actions">
                          <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => saveEdit(nestedReply.id)} disabled={submitting}>Save</button>
                          <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { editingId = null; editText = ''; }}>Cancel</button>
                        </div>
                      </div>
                    {:else}
                      <div class="comment-body">
                        <MarkdownRenderer content={nestedReply.body} mentions={nestedReply.mentions} unnamed={nestedReply.unnamed_mentions} />
                      </div>
                    {/if}
                    <div class="comment-footer">
                      <div class="reaction-bar">
                        {#each REACTION_EMOJIS as emoji}
                          {@const reaction = (nestedReply.reactions || []).find(r => r.emoji === emoji)}
                          {@const count = reaction?.count || 0}
                          {@const me = reaction?.me || false}
                          {#if count > 0 || isMember}
                            <button
                              class="lt-chip reaction-btn"
                              aria-pressed={me}
                              onclick={() => toggleReaction(nestedReply.id, emoji, me)}
                              disabled={!isMember}
                            >
                              {emoji}{#if count > 0}<span class="reaction-count">{count}</span>{/if}
                            </button>
                          {/if}
                        {/each}
                      </div>
                      <div class="comment-actions">
                        {#if isMember}
                          <button class="action-link" onclick={() => startReply(nestedReply.id)}>Reply</button>
                        {/if}
                        {#if isMine(nestedReply)}
                          <button class="action-link" onclick={() => startEdit(nestedReply)}>Edit</button>
                        {/if}
                        {#if isMine(nestedReply) || isAdmin}
                          <button class="action-link danger" onclick={() => deleteComment(nestedReply.id)} disabled={submitting}>
                            {deletingId === nestedReply.id ? 'Confirm delete?' : 'Delete'}
                          </button>
                          {#if deletingId === nestedReply.id && nestedReply.vote_reason}<span class="delete-note lt-muted">{reasonNote(nestedReply)}</span>{/if}
                        {/if}
                        {#if !isMine(nestedReply)}
                          <ReportButton entityType="comment" entityId={nestedReply.id} entityName="this comment" />
                        {/if}
                        {#if !isMine(nestedReply) && nestedReply.author_username}
                          <BlockButton userId={nestedReply.author_id} name={nestedReply.author_name} onBlocked={loadComments} />
                        {/if}
                      </div>
                    </div>

                    {@render replyForm(nestedReply.id, reply.id)}
                    {/if}
                  </div>
                {/each}
              {/if}
            </div>
          {/each}
        {/if}
      </div>
    {/each}

    {#if isMember}
      <div class="new-comment">
        <MentionField bind:value={newComment} {slug} rows={3} placeholder="Add a comment..." disabled={submitting} />
        {@render publicNote()}
        <button class="lt-btn lt-btn-primary" onclick={postComment} disabled={submitting || !newComment.trim()}>
          {submitting ? 'Posting...' : 'Comment'}
        </button>
      </div>
    {/if}
  {/if}
</div>

<style>
  .comment-card {
    padding: 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    margin-bottom: 0.75rem;
  }

  .comment-header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 0.35rem;
  }

  .comment-author {
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--color-text);
  }

  .comment-time {
    font-size: 0.75rem;
    color: var(--color-text-muted);
  }

  .delete-note {
    font-size: 0.75rem;
  }

  .comment-tag {
    font-size: 0.75rem;
    color: var(--color-text-muted);
  }

  .comment-body {
    font-size: 0.9rem;
    line-height: 1.6;
  }

  .comment-body :global(p) {
    margin: 0.25rem 0;
  }

  .comment-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-top: 0.5rem;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .reaction-bar {
    display: flex;
    gap: 0.25rem;
    flex-wrap: wrap;
  }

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

  .reaction-btn:disabled {
    cursor: default;
    opacity: 0.7;
  }

  .reaction-count {
    font-size: 0.75rem;
    font-weight: 500;
    color: var(--color-text);
  }

  .comment-actions {
    display: flex;
    gap: 0.75rem;
  }

  .action-link {
    border: none;
    background: none;
    color: var(--color-primary);
    font-size: 0.8rem;
    cursor: pointer;
    padding: 0;
  }

  .action-link:hover {
    text-decoration: underline;
  }

  .action-link.danger {
    color: var(--color-error);
  }

  .reply-card {
    padding: 0.6rem 0 0.6rem 0.75rem;
    border-left: 2px solid var(--color-border);
    margin-top: 0.5rem;
  }

  .reply-form {
    margin-top: 0.5rem;
    padding: 0.5rem;
    background: var(--color-bg);
    border-radius: var(--radius);
  }

  .reply-form :global(textarea) {
    width: 100%;
    resize: vertical;
    min-height: 60px;
    margin-bottom: 0.35rem;
  }

  .reply-form-actions {
    display: flex;
    gap: 0.4rem;
  }

  .comment-edit :global(textarea) {
    width: 100%;
    resize: vertical;
    min-height: 60px;
    margin-bottom: 0.35rem;
  }

  .comment-edit-actions {
    display: flex;
    gap: 0.4rem;
  }

  .public-note {
    margin: 0 0 0.5rem;
    font-size: 0.85rem;
  }

  .new-comment {
    margin-top: 1rem;
    padding-top: 1rem;
    border-top: 1px solid var(--color-border);
  }

  .new-comment :global(textarea) {
    width: 100%;
    resize: vertical;
    min-height: 80px;
    margin-bottom: 0.5rem;
  }

</style>
