<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { ltTabs } from '../lib/lt.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { formatDay as formatDate } from '../lib/datetime.js';
  import SegmentedControl from '../components/SegmentedControl.svelte';
  import ToggleSwitch from '../components/ToggleSwitch.svelte';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import { reportReasonLabel } from '../lib/aiUse.js';

  // The noticeboard's two settings and its report queue (docs/adr/081).
  // The queue is the patch's own: reports about notices and replies come
  // here, never to the instance panel, and the actions are the kit's
  // three (dismiss, remove, switch replies off), plus applying the AI
  // label to a notice (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
  // decision 7). A reply carries no AI answer, so it cannot be labelled.
  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  let posting = $state('members');
  let repliesDefault = $state(true);
  let hydrated = false;
  $effect(() => {
    if (node && !hydrated) {
      posting = node.notice_posting || 'members';
      repliesDefault = node.notice_replies_default !== false;
      hydrated = true;
    }
  });

  async function save(body, done) {
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body });
      showToast(done, 'success');
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
      hydrated = false;
    }
  }

  function setPosting(v) {
    posting = v;
    save({ notice_posting: v }, v === 'admins' ? 'Only admins put up notices now' : 'Members can put up notices');
  }

  function setRepliesDefault(v) {
    repliesDefault = v;
    save({ notice_replies_default: v }, v ? 'New notices take replies' : 'New notices start with replies off');
  }

  // Report queue.
  let tab = $state('pending');
  let reports = $state([]);
  let loadingReports = $state(true);
  let resolvingId = $state(null);
  let action = $state('dismiss');
  let note = $state('');

  $effect(() => {
    if (slug) loadReports(tab);
  });

  async function loadReports(status) {
    loadingReports = true;
    try {
      reports = await allPages(`nodes/${slug}/reports`, { status });
    } catch {
      reports = [];
    } finally {
      loadingReports = false;
    }
  }

  function startResolve(r) {
    resolvingId = r.id;
    action = 'dismiss';
    note = '';
  }

  async function resolve() {
    try {
      await api(`nodes/${slug}/reports/${resolvingId}`, { method: 'PATCH', body: { action, resolution_note: note.trim() } });
      showToast('Report reviewed', 'success');
      resolvingId = null;
      await loadReports(tab);
    } catch (e) {
      showToast(e.message || 'Could not resolve the report', 'error');
    }
  }
</script>

<div class="lt-fade-in">
  <h2>Noticeboard</h2>
  <p class="lt-muted subtitle">Read by this patch's admins and members, and nobody else.</p>

  <div class="lt-setting">
    <div class="setting-info">
      <span class="setting-label">Who puts up notices</span>
      <span class="setting-desc lt-muted">Members too, or only this patch's admins. Anyone in the room can reply either way.</span>
    </div>
    <SegmentedControl
      options={[{ value: 'members', label: 'Members' }, { value: 'admins', label: 'Admins only' }]}
      value={posting}
      label="Who puts up notices"
      onchange={setPosting}
    />
  </div>

  <div class="lt-setting">
    <div class="setting-info">
      <span class="setting-label">New notices take replies</span>
      <span class="setting-desc lt-muted">The starting position. Each notice's author decides for their own, and can change it later.</span>
    </div>
    <ToggleSwitch checked={repliesDefault} label="New notices take replies" onchange={(e) => setRepliesDefault(e.currentTarget.checked)} />
  </div>

  <h3 class="queue-heading">Reports</h3>
  <p class="lt-muted subtitle">
    Reports about notices, replies and comments under proposals come to this patch's admins. You can dismiss one, remove what was reported, or, for a notice, switch its replies off.
  </p>

  <div class="lt-tabs tabs" role="tablist" aria-label="Reports" use:ltTabs={{ onSelect: (t) => { tab = t.dataset.value; } }}>
    {#each [['pending', 'Pending'], ['resolved', 'Resolved'], ['dismissed', 'Dismissed']] as [key, label]}
      <button role="tab" class="lt-tab" data-value={key} aria-selected={tab === key}>{label}</button>
    {/each}
  </div>

  {#if loadingReports}
    <p class="lt-muted">Loading...</p>
  {:else if reports.length === 0}
    <p class="lt-muted">No {tab} reports.</p>
  {:else}
    <ul class="report-list">
      {#each reports as r (r.id)}
        <li class="report-row">
          <div class="report-head">
            <span class="lt-tag">{r.entity_type}</span>
            {#if r.entity_type === 'comment'}<span class="lt-muted">under a proposal</span>{/if}
            <span class="lt-muted">{formatDate(r.created_at)}</span>
            {#if !r.about_you}<span class="lt-muted">reported by {r.reporter_name}</span>{/if}
          </div>
          <p class="report-target">
            {#if r.gone}
              <span class="lt-muted">Already taken down.</span>
            {:else if r.entity_type === 'comment'}
              <a href="/patches/{slug}/governance/{r.proposal_id}" onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/${r.proposal_id}`); }}>
                {r.target}
              </a>
            {:else}
              <a href="/patches/{slug}/noticeboard/{r.notice_id}" onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/noticeboard/${r.notice_id}`); }}>
                {r.target}
              </a>
            {/if}
          </p>
          <p class="report-reason">{reportReasonLabel(r.reason)}</p>
          {#if r.details}<p class="lt-muted report-details">{r.details}</p>{/if}

          {#if tab === 'pending' && r.about_you}
            <!-- A report about this admin's own comment is not theirs to
                 answer (decision 7 of the comment-report ADR). -->
            <p class="lt-muted report-details">This is about your comment. Another admin answers it, or the instance admins if nobody does within a day.</p>
          {:else if tab === 'pending'}
            {#if resolvingId === r.id}
              <div class="resolve-form">
                <label class="lt-label">
                  Action
                  <select class="lt-field" bind:value={action}>
                    <option value="dismiss">Dismiss, leave it up</option>
                    {#if !r.gone}
                      <option value="remove">Remove the {r.entity_type}</option>
                      {#if r.entity_type !== 'comment'}
                        <option value="close_replies">Switch replies off on the notice</option>
                      {/if}
                      {#if r.entity_type === 'notice'}
                        <option value="label">Apply the Made with AI label</option>
                      {/if}
                    {/if}
                  </select>
                </label>
                <label class="lt-label">
                  Note
                  <textarea class="lt-field" bind:value={note} rows="2" placeholder="Optional"></textarea>
                </label>
                <div class="lt-actions resolve-actions">
                  {#if action === 'remove'}
                    <ConfirmAction label="Confirm" confirmLabel="Yes, remove it" variant="danger" onConfirm={resolve} />
                  {:else}
                    <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={resolve}>Confirm</button>
                  {/if}
                  <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => resolvingId = null}>Cancel</button>
                </div>
              </div>
            {:else}
              <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => startResolve(r)}>Review</button>
            {/if}
          {:else if r.resolution_note}
            <p class="lt-muted report-details">Note: {r.resolution_note}</p>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  h2 { font-size: 1.2rem; margin-bottom: 0.25rem; }
  .subtitle { font-size: 0.85rem; margin-bottom: 1.25rem; }
  .setting-info { display: flex; flex-direction: column; gap: 0.1rem; }
  .setting-label { font-size: 0.92rem; font-weight: 500; color: var(--color-text); }
  .setting-desc { font-size: 0.8rem; }
  .queue-heading { font-size: 1rem; margin: 1.75rem 0 0.25rem; }
  .tabs { margin-bottom: 0.75rem; }
  .report-list { list-style: none; padding: 0; margin: 0; }
  .report-row { padding: 0.75rem 0; border-bottom: 1px solid var(--color-border); font-size: 0.9rem; }
  .report-head { display: flex; gap: 0.6rem; align-items: center; font-size: 0.8rem; margin-bottom: 0.25rem; }
  .report-target { margin: 0.2rem 0; }
  .report-target a { color: var(--color-text); font-weight: 500; }
  .report-reason { margin: 0.2rem 0; font-weight: 500; }
  .report-details { font-size: 0.82rem; margin: 0.2rem 0; }
  .resolve-form { display: flex; flex-direction: column; gap: 0.5rem; margin-top: 0.5rem; max-width: 30rem; }
</style>
