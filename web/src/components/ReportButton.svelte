<script>
  /**
   * Report affordance — lets any signed-in person flag a patch, event, or
   * person to the instance admins. Posts to POST /api/v1/reports, which
   * feeds the admin review queue (/admin/reports). Renders nothing for
   * signed-out visitors or when there's no target id yet.
   *
   * The reason vocabulary mirrors the "Unacceptable behavior" section of
   * the default lining (internal/governance/defaults.go), so what people
   * report against matches the standards they agreed to.
   */
  import { Flag } from 'phosphor-svelte';
  import Modal from './Modal.svelte';
  import { api } from '../lib/api.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { reportReasonLabel } from '../lib/aiUse.js';

  let {
    entityType,       // 'node' | 'event' | 'proposal' | 'user' | 'notice' | 'reply' | 'comment'
    entityId = '',
    entityName = '',
    // 'headless' renders the modal with no trigger of its own, for a host
    // that owns the trigger — the patch profile's overflow (docs/adr/042).
    // The trigger cannot live in that menu: opening the modal closes the
    // menu, and a modal mounted inside it would be destroyed with it.
    variant = 'button',
    open = $bindable(false),
  } = $props();

  // Each reason is sent as its words, except unlabelled AI, which is sent
  // as a code the moderation queues act on: its first action is to apply
  // the label (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
  // decision 7). It applies only where the question is asked, so not to a
  // person or a reply.
  const REASONS = [
    { value: 'Harassment or intimidation', label: 'Harassment or intimidation' },
    { value: 'Hate speech or discrimination', label: 'Hate speech or discrimination' },
    { value: 'Threats or incitement', label: 'Threats or incitement' },
    { value: 'Sharing private information', label: 'Sharing private information' },
    { value: 'Spam or scam', label: 'Spam or scam' },
    { value: 'Impersonation', label: 'Impersonation' },
    { value: 'unlabelled_ai', label: reportReasonLabel('unlabelled_ai'), ai: true },
    { value: 'Something else', label: 'Something else' },
  ];

  const NOUN = { node: 'patch', event: 'event', proposal: 'proposal', user: 'person', notice: 'notice', reply: 'reply', comment: 'comment' };
  const AI_ASKED = new Set(['node', 'event', 'proposal', 'notice']);

  let reasons = $derived(REASONS.filter((r) => !r.ai || AI_ASKED.has(entityType)));
  let reason = $state(REASONS[0].value);
  let details = $state('');
  let submitting = $state(false);

  function reset() {
    reason = REASONS[0].value;
    details = '';
  }

  async function submit() {
    if (submitting) return;
    submitting = true;
    try {
      await api('reports', {
        method: 'POST',
        body: { entity_type: entityType, entity_id: entityId, reason, details },
      });
      showToast('Report submitted. An admin will review it.', 'success');
      open = false;
      reset();
    } catch (e) {
      showToast(e.message || 'Could not submit report', 'error');
    } finally {
      submitting = false;
    }
  }
</script>

{#if isLoggedIn() && entityId}
  {#if variant !== 'headless'}
    <button class="report-trigger" onclick={() => (open = true)} title="Report this {NOUN[entityType]}">
      <Flag size={13} weight="duotone" />
      <span>Report</span>
    </button>
  {/if}

  <Modal {open} label="Report this {NOUN[entityType]}" onClose={() => { open = false; }}>
    <h2 class="report-title">Report this {NOUN[entityType]}</h2>
    <p class="report-sub">
      {entityType === 'comment'
        ? "Reports go to this patch's admins first, and to the instance admins if nobody answers within a day."
        : entityType === 'notice' || entityType === 'reply'
          ? "Reports go to this patch's admins."
          : 'Reports go to the instance admins, who review them against the community lining.'}{entityName ? ` You're reporting ${entityName}.` : ''}
    </p>

    <label class="form-label">
      Reason
      <select class="lt-field" bind:value={reason}>
        {#each reasons as r (r.value)}<option value={r.value}>{r.label}</option>{/each}
      </select>
    </label>

    <label class="form-label">
      Details <span class="optional">(optional)</span>
      <textarea
        class="lt-field"
        bind:value={details}
        rows="4"
        placeholder="Anything that helps an admin understand what happened."
      ></textarea>
    </label>

    <div class="report-actions">
      <button class="lt-btn lt-btn-secondary" onclick={() => { open = false; }} disabled={submitting}>
        Cancel
      </button>
      <button class="lt-btn lt-btn-primary" onclick={submit} disabled={submitting}>
        {submitting ? 'Submitting…' : 'Submit report'}
      </button>
    </div>
  </Modal>
{/if}

<style>
  .report-trigger {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.25rem 0.5rem;
    border: none;
    background: none;
    color: var(--color-text-muted);
    font-size: 0.8rem;
    font-weight: 500;
    cursor: pointer;
    border-radius: var(--radius);
    transition: color 100ms ease, background 100ms ease;
  }

  .report-trigger:hover {
    color: var(--color-text);
    background: var(--color-overlay);
  }

  .report-title {
    font-size: 1.15rem;
    font-weight: 700;
    margin-bottom: 0.4rem;
    padding-right: 1.5rem;
  }

  .report-sub {
    font-size: 0.85rem;
    color: var(--color-text-muted);
    line-height: 1.5;
    margin-bottom: 1.25rem;
  }

  .form-label {
    display: block;
    font-size: 0.82rem;
    font-weight: 600;
    margin-bottom: 1rem;
  }

  .optional {
    font-weight: 400;
    color: var(--color-text-muted);
  }

  .form-label select,
  .form-label textarea {
    display: block;
    width: 100%;
    margin-top: 0.4rem;
  }

  .report-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
</style>
