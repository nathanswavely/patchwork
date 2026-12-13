<script>
  import { api } from '../lib/api.js';
  import { ltTabs } from '../lib/lt.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { adminInboxChanged } from '../stores/adminInbox.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import ErrorState from '../components/ErrorState.svelte';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import { formatDay as formatDate } from '../lib/datetime.js';
  import { navigate, getQuery, getPath, replaceRoute } from '../stores/router.svelte.js';
  import LabelMessagesQueue from '../components/LabelMessagesQueue.svelte';
  import { reportReasonLabel } from '../lib/aiUse.js';

  // Reports about things people saw, and feedback people wrote to the
  // quilt (docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md).
  // ?tab=messages opens the second; the query keeps its old name so links
  // already sent in notifications still land on it.
  let section = $state(getQuery().get('tab') === 'messages' ? 'messages' : 'reports');

  function pickSection(next) {
    section = next;
    replaceRoute(next === 'messages' ? `${getPath()}?tab=messages` : getPath());
  }

  let reports = $state([]);
  let loading = $state(true);
  let error = $state('');
  let activeTab = $state('pending');
  let nextCursor = $state('');
  let resolvingId = $state(null);
  let resolutionNote = $state('');
  let selectedAction = $state('dismiss');

  // What a report is about, in the UI's words rather than the table's.
  const ENTITY_LABELS = { node: 'patch', event: 'event', proposal: 'proposal', user: 'person', comment: 'comment' };

  // Where the AI label can be applied
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md, decision 7):
  // the text of a patch, event or proposal, and the image of a patch or event.
  const LABELLABLE = new Set(['node', 'event', 'proposal']);
  const IMAGE_LABELLABLE = new Set(['node', 'event']);

  const tabs = [
    { key: 'pending', label: 'Pending' },
    { key: 'reviewed', label: 'Reviewed' },
    { key: 'resolved', label: 'Resolved' },
    { key: 'dismissed', label: 'Dismissed' },
  ];

  $effect(() => {
    void activeTab;
    void section;
    if (section !== 'reports') return;
    loadReports();
  });

  async function loadReports(append = false) {
    if (!append) {
      loading = true;
      reports = [];
      nextCursor = '';
    }
    error = '';
    try {
      const cursor = append ? nextCursor : '';
      const params = new URLSearchParams({ status: activeTab });
      if (cursor) params.set('after', cursor);
      const data = await api(`admin/reports?${params}`);
      if (append) {
        reports = [...reports, ...data.items];
      } else {
        reports = data.items;
      }
      nextCursor = data.next_cursor || '';
    } catch (e) {
      error = e.message;
    }
    loading = false;
  }

  function openResolve(reportId) {
    resolvingId = reportId;
    resolutionNote = '';
    selectedAction = 'dismiss';
  }

  function cancelResolve() {
    resolvingId = null;
  }

  // Dismissing is the queue's most common answer, so it is a button of its
  // own rather than the default of a select behind Resolve: two taps on the
  // card instead of three, and no form to open. It confirms first, and the
  // other outcomes keep the form.
  async function dismissReport(reportId) {
    try {
      await api(`admin/reports/${reportId}`, {
        method: 'PATCH',
        body: { status: 'dismissed', resolution_note: '', action: 'dismiss' },
      });
      adminInboxChanged();
      showToast('Report resolved', 'success');
      if (resolvingId === reportId) resolvingId = null;
      loadReports();
    } catch (e) {
      showToast(e.message, 'error');
    }
  }

  async function submitResolve() {
    if (!resolvingId) return;
    try {
      const statusMap = {
        dismiss: 'dismissed',
        warn: 'resolved',
        remove_content: 'resolved',
        suspend_user: 'resolved',
        reset_appearance: 'resolved',
        label: 'resolved',
        label_image: 'resolved',
      };
      await api(`admin/reports/${resolvingId}`, {
        method: 'PATCH',
        body: {
          status: statusMap[selectedAction],
          resolution_note: resolutionNote,
          action: selectedAction,
        },
      });
      adminInboxChanged();
      showToast('Report resolved', 'success');
      resolvingId = null;
      loadReports();
    } catch (e) {
      showToast(e.message, 'error');
    }
  }

</script>

<div class="lt-fade-in">
  <div class="page-header">
    <h1>Reports</h1>
  </div>

  <div class="lt-tabs tabs" role="tablist" aria-label="Reports and feedback" use:ltTabs={{ onSelect: (t) => pickSection(t.dataset.value) }}>
    <button role="tab" class="lt-tab" data-value="reports" aria-selected={section === 'reports'}>Reports</button>
    <button role="tab" class="lt-tab" data-value="messages" aria-selected={section === 'messages'}>Feedback</button>
  </div>

  {#if section === 'messages'}
    <LabelMessagesQueue />
  {:else}
  <div class="lt-tabs tabs" role="tablist" aria-label="Reports" use:ltTabs={{ onSelect: (t) => { activeTab = t.dataset.value; } }}>
    {#each tabs as tab}
      <button
        role="tab"
        class="lt-tab"
        data-value={tab.key}
        aria-selected={activeTab === tab.key}
      >
        {tab.label}
      </button>
    {/each}
  </div>

  {#if loading}
    <Skeleton lines={4} />
  {:else if error}
    <ErrorState message={error} retry={() => loadReports()} />
  {:else if reports.length === 0}
    <p class="lt-muted" style="text-align: center; padding: 2rem 0;">No {activeTab} reports.</p>
  {:else}
    <div class="report-list">
      {#each reports as report (report.id)}
        <div class="lt-card report-card">
          <div class="report-header">
            <span class="lt-pill">{ENTITY_LABELS[report.entity_type] || report.entity_type}</span>
            <span class="report-date lt-muted">{formatDate(report.created_at)}</span>
          </div>
          <div class="report-body">
            <div class="report-meta">
              <span>Reported by <strong>{report.reporter_name || 'Unknown'}</strong></span>
              {#if report.target_name}
                <span class="lt-muted"> &middot; Target: {#if report.target_link}<a
                    href={report.target_link}
                    class="target-link"
                    onclick={(e) => { e.preventDefault(); navigate(report.target_link); }}
                  ><strong>{report.target_name}</strong></a>{:else}<strong>{report.target_name}</strong>{/if}</span>
              {/if}
            </div>
            {#if report.entity_type === 'comment'}
              <p class="report-details lt-muted">Sent to this patch's admins first. Nobody answered within 24 hours.</p>
            {/if}
            <p class="report-reason">{reportReasonLabel(report.reason)}</p>
            {#if report.details}
              <p class="report-details lt-muted">{report.details}</p>
            {/if}
          </div>

          {#if activeTab === 'pending'}
            {#if resolvingId === report.id}
              <div class="resolve-form">
                <label class="form-label">
                  Action
                  <select class="lt-field" bind:value={selectedAction}>
                    <option value="dismiss">Dismiss</option>
                    {#if report.entity_type !== 'comment'}
                      <option value="warn">Warn</option>
                    {/if}
                    <option value="remove_content">Remove content</option>
                    {#if report.entity_type === 'node'}
                      <option value="reset_appearance">Reset appearance</option>
                    {/if}
                    {#if LABELLABLE.has(report.entity_type)}
                      <option value="label">Apply the Made with AI label</option>
                    {/if}
                    {#if IMAGE_LABELLABLE.has(report.entity_type)}
                      <option value="label_image">Label the image as made with AI</option>
                    {/if}
                    {#if report.entity_type !== 'comment'}
                      <option value="suspend_user">Suspend user</option>
                    {/if}
                  </select>
                </label>
                <label class="form-label">
                  Resolution note
                  <textarea class="lt-field" bind:value={resolutionNote} rows="2" placeholder="Optional note..."></textarea>
                </label>
                {#if selectedAction === 'suspend_user'}
                  <p class="warning-text">This will suspend the reported user's account.</p>
                {:else if selectedAction === 'reset_appearance'}
                  <p class="warning-text">
                    This clears the patch's chosen tile, so the quilt decides its look again.
                    The patch itself is untouched.
                  </p>
                {:else if selectedAction === 'label'}
                  <p class="warning-text">This marks the text as made with AI and records that you did it.</p>
                {:else if selectedAction === 'label_image'}
                  <p class="warning-text">This marks the image as made with AI and records that you did it.</p>
                {/if}
                <div class="resolve-actions">
                  {#if selectedAction === 'suspend_user'}
                    <ConfirmAction
                      label="Confirm"
                      confirmLabel="Yes, suspend user"
                      variant="danger"
                      onConfirm={submitResolve}
                    />
                  {:else}
                    <button class="lt-btn lt-btn-primary" onclick={submitResolve}>Confirm</button>
                  {/if}
                  <button class="lt-btn lt-btn-secondary" onclick={cancelResolve}>Cancel</button>
                </div>
              </div>
            {:else}
              <div class="report-actions">
                <ConfirmAction
                  label="Dismiss"
                  confirmLabel="Dismiss"
                  onConfirm={() => dismissReport(report.id)}
                />
                <button class="lt-btn lt-btn-secondary" onclick={() => openResolve(report.id)}>Resolve</button>
              </div>
            {/if}
          {/if}

          {#if report.resolution_note}
            <div class="resolution-note lt-muted">
              Resolution: {report.resolution_note}
            </div>
          {/if}
        </div>
      {/each}
    </div>

    {#if nextCursor}
      <div style="text-align: center; padding: 1rem 0;">
        <button class="lt-btn lt-btn-secondary" onclick={() => loadReports(true)}>Load more</button>
      </div>
    {/if}
  {/if}
  {/if}
</div>

<style>
  .page-header {
    padding: 1.5rem 0 1rem;
  }

  .tabs {
    margin-bottom: 1.5rem;
  }

  .report-list {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .report-card {
    padding: 1rem;
  }

  .report-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 0.5rem;
  }

  .report-date {
    font-size: 0.8rem;
  }

  .report-meta {
    font-size: 0.85rem;
    margin-bottom: 0.4rem;
  }

  .report-reason {
    font-size: 0.9rem;
    margin-bottom: 0.25rem;
  }

  .report-details {
    font-size: 0.85rem;
  }

  .report-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.75rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border);
  }

  .target-link {
    color: inherit;
  }

  .resolve-form {
    margin-top: 0.75rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border);
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .form-label {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }

  .resolve-actions {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.25rem;
  }

  .warning-text {
    font-size: 0.85rem;
    color: var(--color-error);
    font-weight: 500;
    margin: 0;
  }

  .resolution-note {
    margin-top: 0.5rem;
    padding-top: 0.5rem;
    border-top: 1px solid var(--color-border);
    font-size: 0.85rem;
  }
</style>
