<script>
  import PersonName from '../components/PersonName.svelte';
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate, getPath } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { formatRelative } from '../lib/datetime.js';
  import HiddenByBlock from '../components/HiddenByBlock.svelte';
  import MarkdownRenderer from '../components/MarkdownRenderer.svelte';
  import MentionField from '../components/MentionField.svelte';
  import SegmentedControl from '../components/SegmentedControl.svelte';
  import AIUseQuestion from '../components/AIUseQuestion.svelte';
  import MadeWithAI from '../components/MadeWithAI.svelte';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import { getAiDisclosure } from '../stores/quilt.svelte.js';

  // The noticeboard (docs/adr/081): the room's, and only the room's. The
  // server refuses everyone else; this page just says so kindly.
  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let membershipRole = $derived(patch.value.membershipRole);
  let inRoom = $derived(membershipRole === 'member' || membershipRole === 'admin');
  let composing = $derived(getPath().endsWith('/noticeboard/new'));

  let notices = $state([]);
  let nextCursor = $state('');
  let mayPost = $state(false);
  let noticePosting = $state('members');
  let repliesDefault = $state(true);
  let loading = $state(true);
  let error = $state('');

  $effect(() => {
    if (slug && inRoom) loadNotices();
    else loading = false;
  });

  async function loadNotices(after = '') {
    if (!after) loading = true;
    error = '';
    try {
      const q = after ? `?after=${encodeURIComponent(after)}` : '';
      const data = await api(`nodes/${slug}/notices${q}`);
      // A notice unpinned since page one comes round again here.
      const seen = new Set(after ? notices.map((n) => n.id) : []);
      const items = (data.items || []).filter((n) => !seen.has(n.id));
      notices = after ? [...notices, ...items] : items;
      nextCursor = data.next_cursor || '';
      mayPost = !!data.may_post;
      noticePosting = data.notice_posting || 'members';
      repliesDefault = data.replies_default !== false;
    } catch (e) {
      error = e.message || 'Failed to load the noticeboard';
    } finally {
      loading = false;
    }
  }

  // Composer. A notice is born quiet: "Tell members" is off unless the
  // author reaches for it, and it is the only way a notice rings the bell.
  let title = $state('');
  let body = $state('');
  let imageUrl = $state('');
  let imageAlt = $state('');
  let repliesOpen = $state(true);
  let tellMembers = $state(false);
  // Whether AI wrote the notice
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). A notice's
  // image is not asked about.
  let aiUse = $state(null);
  let previewMode = $state(false);
  let submitting = $state(false);

  $effect(() => {
    if (composing) repliesOpen = repliesDefault;
  });

  function openComposer() {
    title = ''; body = ''; imageUrl = ''; imageAlt = '';
    tellMembers = false; previewMode = false; aiUse = null;
    navigate(`/patches/${slug}/noticeboard/new`);
  }

  async function putUp() {
    if (!title.trim()) { showToast('A notice needs a title', 'error'); return; }
    const aiMissing = aiAnswerMissing(getAiDisclosure(), aiUse);
    if (aiMissing) { showToast(aiMissing, 'error'); return; }
    submitting = true;
    try {
      const n = await api(`nodes/${slug}/notices`, {
        method: 'POST',
        body: {
          title: title.trim(),
          body: body.trim(),
          image_url: imageUrl.trim(),
          image_alt: imageAlt.trim(),
          replies_open: repliesOpen,
          tell_members: tellMembers,
          ai_use: aiField(getAiDisclosure(), aiUse),
        },
      });
      showToast(tellMembers ? 'Notice put up and members told' : 'Notice put up', 'success');
      navigate(`/patches/${slug}/noticeboard/${n.id}`);
    } catch (e) {
      showToast(e.message || 'Could not put up the notice', 'error');
    } finally {
      submitting = false;
    }
  }
</script>

{#if !inRoom}
  <div class="lt-empty">
    <p class="lt-empty-title">The noticeboard is for this patch's members.</p>
    <p class="lt-muted">Become a member to read and put up notices.</p>
  </div>
{:else if composing}
  <div class="noticeboard-page">
    <h2 class="page-title">Put up a notice</h2>
    <form class="notice-form" onsubmit={(e) => { e.preventDefault(); putUp(); }}>
      <div class="field">
        <label class="lt-label" for="notice-title">Title</label>
        <input class="lt-field" id="notice-title" type="text" bind:value={title} maxlength="140" disabled={submitting} placeholder="Notice title" />
      </div>

      <div class="field">
        <label class="lt-label" for="notice-body">
          <span>Notice</span>
          <SegmentedControl
            options={[{ value: 'write', label: 'Write' }, { value: 'preview', label: 'Preview' }]}
            value={previewMode ? 'preview' : 'write'}
            label="Write or preview"
            onchange={(v) => { previewMode = v === 'preview'; }}
          />
        </label>
        {#if previewMode}
          <div class="preview-pane">
            {#if body.trim()}
              <MarkdownRenderer content={body} />
            {:else}
              <span class="lt-muted">Nothing to preview</span>
            {/if}
          </div>
        {:else}
          <MentionField id="notice-body" bind:value={body} {slug} rows={8} disabled={submitting}
            placeholder="Markdown is supported. Type @ to mention someone in this patch." />
        {/if}
      </div>

      {#if getAiDisclosure() !== 'off'}
        <div class="field">
          <AIUseQuestion bind:value={aiUse} disabled={submitting} />
        </div>
      {/if}

      <div class="field">
        <label class="lt-label" for="notice-image">Image address</label>
        <input class="lt-field" id="notice-image" type="url" bind:value={imageUrl} disabled={submitting} placeholder="https://..." />
        <p class="hint lt-muted">Link a flyer or photo you already have online. Patchwork points at it and never keeps a copy.</p>
      </div>
      {#if imageUrl.trim()}
        <div class="field">
          <label class="lt-label" for="notice-image-alt">Describe the image</label>
          <input class="lt-field" id="notice-image-alt" type="text" bind:value={imageAlt} disabled={submitting} placeholder="Alt text for the image" />
        </div>
      {/if}

      <label class="lt-check check-row">
        <input type="checkbox" bind:checked={repliesOpen} disabled={submitting} />
        <span>
          <strong>Take replies</strong>
          <span class="lt-muted">You or an admin can switch this off later. Existing replies stay.</span>
        </span>
      </label>

      <label class="lt-check check-row">
        <input type="checkbox" bind:checked={tellMembers} disabled={submitting} />
        <span>
          <strong>Tell members</strong>
          <span class="lt-muted">Rings the bell for every member of this patch. Off, the notice waits here for people to walk in.</span>
        </span>
      </label>

      <div class="lt-actions form-actions">
        <button type="submit" class="lt-btn lt-btn-primary" disabled={submitting}>{submitting ? 'Putting up…' : 'Put up notice'}</button>
        <button type="button" class="lt-btn lt-btn-secondary" onclick={() => navigate(`/patches/${slug}/noticeboard`)} disabled={submitting}>Cancel</button>
      </div>
    </form>
  </div>
{:else}
  <div class="noticeboard-page">
    <div class="board-header">
      <p class="lt-muted board-hint">
        Read by this patch's admins and members, and nobody else.
        {#if noticePosting === 'admins'}
          Its admins put up the notices.
        {/if}
      </p>
      {#if mayPost}
        <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={openComposer}>Put up a notice</button>
      {/if}
    </div>

    {#if loading}
      <p class="lt-muted">Loading the noticeboard...</p>
    {:else if error}
      <p class="lt-error-text">{error}</p>
    {:else if notices.length === 0}
      <div class="lt-empty">
        <p class="lt-empty-title">Nothing on the board yet.</p>
        {#if mayPost}
          <p class="lt-muted">Put up the first notice.</p>
        {/if}
      </div>
    {:else}
      <ul class="notice-list">
        {#each notices as n (n.id)}
          <li class="notice-row">
            {#if n.hidden_by_block}
              <HiddenByBlock username={n.author_username} name={n.author_display_name || n.author_username} />
              <!-- The thread keeps its shape (decision 2): other people's
                   replies are under it, and an admin's tools are on its page. -->
              <div class="notice-meta lt-muted">
                {#if n.pinned_at}<span class="mark">pinned</span>{/if}
                <a href="/patches/{slug}/noticeboard/{n.id}"
                  onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/noticeboard/${n.id}`); }}>
                  {n.reply_count === 1 ? '1 reply' : `${n.reply_count || 0} replies`}
                </a>
              </div>
            {:else}
            <a href="/patches/{slug}/noticeboard/{n.id}" class="notice-title"
              onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/noticeboard/${n.id}`); }}>
              {n.title}
            </a>
            <div class="notice-meta lt-muted">
              <span><PersonName name={n.author_display_name} username={n.author_username} patchName={n.author_patch_name} /></span>
              <span>{formatRelative(n.created_at)}</span>
              {#if n.pinned_at}<span class="mark">pinned</span>{/if}
              {#if n.members_told}<span class="mark">members told</span>{/if}
              <MadeWithAI value={n.ai_use} />
              {#if n.replies_open}
                <span>{n.reply_count === 1 ? '1 reply' : `${n.reply_count} replies`}</span>
              {:else}
                <span class="mark">replies off{#if n.reply_count > 0}{' · '}{n.reply_count} kept{/if}</span>
              {/if}
            </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if nextCursor}
        <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => loadNotices(nextCursor)}>Older notices</button>
      {/if}
    {/if}
    <p class="modlog-link lt-muted">
      <a href="/patches/{slug}/moderation" onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/moderation`); }}>Moderation log</a>:
      what this patch's admins did to keep order.
    </p>
  </div>
{/if}

<style>

  .board-header {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    gap: 1rem;
    margin-bottom: 1rem;
  }
  .board-hint { font-size: 0.85rem; margin: 0; }
  .modlog-link { font-size: 0.82rem; margin-top: 1.5rem; }
  .page-title { font-size: 1.2rem; margin-bottom: 1rem; }

  .notice-list { list-style: none; padding: 0; margin: 0 0 1rem; }
  .notice-row {
    padding: 0.7rem 0;
    border-bottom: 1px solid var(--color-border);
  }
  .notice-row:last-child { border-bottom: none; }
  .notice-title {
    font-weight: 600;
    color: var(--color-text);
    text-decoration: none;
    font-size: 0.95rem;
  }
  .notice-title:hover { color: var(--color-primary); }
  .notice-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem 0.75rem;
    font-size: 0.78rem;
    margin-top: 0.2rem;
  }
  .mark {
    border: 1px solid var(--color-border);
    border-radius: 999px;
    padding: 0 0.45rem;
  }

  .notice-form { display: flex; flex-direction: column; gap: 1rem; max-width: 40rem; }
  .field { display: flex; flex-direction: column; gap: 0.25rem; }
  /* The label's words and its Write/Preview toggle share a line. */
  .field > label {
    flex-direction: row;
    justify-content: space-between;
    align-items: center;
  }
  .hint { font-size: 0.78rem; margin: 0; }
  .preview-pane {
    min-height: 8rem;
    padding: 0.65rem;
    border: 1px dashed var(--color-border);
    border-radius: var(--radius);
  }
  /* Words and a muted line under them: the box sits by the first line. */
  .check-row {
    gap: 0.6rem;
    align-items: flex-start;
    font-size: 0.9rem;
  }
  .check-row input { margin-top: 0.25rem; }
  .check-row span > .lt-muted { display: block; font-size: 0.8rem; }

  /* The hint keeps a readable measure and the button its one line: when
     they do not fit together the button wraps below instead of folding
     its own label. */
  .board-header { flex-wrap: wrap; }
  .board-hint { flex: 1 1 16rem; min-width: 0; }
  .board-header .lt-btn { white-space: nowrap; }
</style>
