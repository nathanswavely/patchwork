<script>
  /**
   * The Messages tab of the instance queue: what people wrote through the
   * Label's form (docs/adr/2026-12-02-the-label-takes-a-message.md).
   * Message text and addresses are plain text here, never markup.
   *
   * A signed-in sender's message may be marked handled with a reply, which
   * reaches them as a notification (docs/adr/2026-12-08-a-message-gets-one-answer.md).
   * One answer, not a thread: a sender with more to say writes again.
   */
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { formatDay as formatDate } from '../lib/datetime.js';
  import { navigate } from '../stores/router.svelte.js';
  import { adminInboxChanged } from '../stores/adminInbox.svelte.js';
  import { LABEL_MESSAGE_TOPICS, labelMessageTopic, mailtoSafe } from '../lib/labelMessage.js';
  import Skeleton from './Skeleton.svelte';
  import ErrorState from './ErrorState.svelte';

  const STATUSES = [
    { value: 'pending', label: 'Waiting' },
    { value: 'handled', label: 'Handled' },
    { value: 'dismissed', label: 'Dismissed' },
    { value: 'all', label: 'All' },
  ];

  let messages = $state([]);
  let loading = $state(true);
  let error = $state('');
  let status = $state('pending');
  let topic = $state('');
  let busyId = $state('');
  // What the admin is writing back, by message id, until it is sent.
  let replies = $state({});

  $effect(() => {
    void status;
    void topic;
    load();
  });

  // Paged like the reports queue beside it: the form is open to anyone, so
  // the server sends twenty at a time and Load more asks for the next.
  let nextCursor = $state('');

  async function load(append = false) {
    if (!append) {
      loading = true;
      nextCursor = '';
    }
    error = '';
    try {
      const params = new URLSearchParams({ status });
      if (topic) params.set('topic', topic);
      if (append && nextCursor) params.set('after', nextCursor);
      const data = await api(`admin/label/messages?${params}`);
      messages = append ? [...messages, ...(data.messages || [])] : (data.messages || []);
      nextCursor = data.next_cursor || '';
    } catch (e) {
      error = e.message;
    }
    loading = false;
  }

  async function answer(m, action) {
    busyId = m.id;
    // A reply goes only with handled; dismissing tells nobody.
    const reply = action === 'handled' ? (replies[m.id] || '').trim() : '';
    const body = reply ? { action, reply } : { action };
    try {
      const updated = await api(`admin/label/messages/${m.id}`, { method: 'PATCH', body });
      showToast(action === 'handled' ? (reply ? 'Reply sent' : 'Marked handled') : 'Dismissed', 'success');
      // The Review badge counts waiting messages too.
      adminInboxChanged();
      delete replies[m.id];
      if (status === 'pending') {
        messages = messages.filter((x) => x.id !== m.id);
      } else {
        messages = messages.map((x) => (x.id === m.id ? updated : x));
      }
    } catch (e) {
      showToast(e.message, 'error');
    }
    busyId = '';
  }
</script>

<div class="msg-filters">
  <label class="msg-filter">
    Status
    <select class="lt-field" bind:value={status}>
      {#each STATUSES as s (s.value)}<option value={s.value}>{s.label}</option>{/each}
    </select>
  </label>
  <label class="msg-filter">
    Topic
    <select class="lt-field" bind:value={topic}>
      <option value="">Any topic</option>
      {#each LABEL_MESSAGE_TOPICS as t (t.value)}<option value={t.value}>{t.label}</option>{/each}
    </select>
  </label>
</div>

{#if loading}
  <Skeleton lines={4} />
{:else if error}
  <ErrorState message={error} retry={() => load()} />
{:else if messages.length === 0}
  <p class="lt-muted" style="text-align: center; padding: 2rem 0;">{status === 'pending' ? 'No messages waiting.' : 'No messages.'}</p>
{:else}
  <div class="msg-list">
    {#each messages as m (m.id)}
      <div class="lt-card msg-card">
        <div class="msg-header">
          <span class="lt-pill">{labelMessageTopic(m.topic)}</span>
          <span class="msg-date lt-muted">{formatDate(m.created_at)}</span>
        </div>
        <p class="msg-text">{m.body}</p>
        <p class="msg-from">
          {#if m.sender}
            From
            <a
              href={`/users/${m.sender.username}`}
              onclick={(e) => { e.preventDefault(); navigate(`/users/${m.sender.username}`); }}
            ><strong>{m.sender.display_name || m.sender.username}</strong> @{m.sender.username}</a>
          {:else if m.reply_to}
            From {#if mailtoSafe(m.reply_to)}<a href={`mailto:${m.reply_to}`}>{m.reply_to}</a>{:else}{m.reply_to}{/if}
          {:else}
            <span class="lt-muted">No account and no address. There is nobody to answer.</span>
          {/if}
        </p>
        {#if m.topic === 'broken'}
          <dl class="msg-sent-with">
            <dt>Page</dt><dd>{m.page}</dd>
            <dt>Quilt version</dt><dd>{m.quilt_version}</dd>
            <dt>Client</dt><dd>{m.client}</dd>
          </dl>
        {/if}
        {#if m.status === 'pending'}
          {#if m.sender}
            <div class="msg-reply">
              <label class="lt-label" for={`reply-${m.id}`}><span>Reply to @{m.sender.username} <span class="lt-optional">(optional)</span></span></label>
              <textarea
                id={`reply-${m.id}`}
                class="lt-field"
                rows="3"
                maxlength="4000"
                bind:value={replies[m.id]}
                disabled={busyId === m.id}
              ></textarea>
              <span class="lt-hint">Sent when you mark this handled, as a notification and by email if they get email. They can't reply to it; to say more, they write again.</span>
            </div>
          {/if}
          <div class="msg-actions">
            <button class="lt-btn lt-btn-primary" disabled={busyId === m.id} onclick={() => answer(m, 'handled')}>{(replies[m.id] || '').trim() ? 'Send reply and mark handled' : 'Mark handled'}</button>
            <button class="lt-btn lt-btn-secondary" disabled={busyId === m.id} onclick={() => answer(m, 'dismiss')}>Dismiss</button>
          </div>
        {:else if m.status === 'handled'}
          <!-- A blank handle is a deleted account: say what happened, not who. -->
          {#if m.reply}
            <div class="msg-reply-sent">
              <span class="lt-muted">Reply sent</span>
              <p class="msg-text">{m.reply}</p>
            </div>
          {/if}
          <p class="msg-answered lt-muted">{#if m.handled_by_username}Handled by @{m.handled_by_username}{:else}Handled{/if}</p>
        {:else if m.status === 'dismissed'}
          <p class="msg-answered lt-muted">{#if m.handled_by_username}Dismissed by @{m.handled_by_username}{:else}Dismissed{/if}</p>
        {/if}
      </div>
    {/each}
  </div>
  {#if nextCursor}
    <div style="text-align: center; padding: 1rem 0;">
      <button class="lt-btn lt-btn-secondary" onclick={() => load(true)}>Load more</button>
    </div>
  {/if}
{/if}

<style>
  .msg-filters {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    margin-bottom: 1rem;
  }
  .msg-filter {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }
  .msg-list {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .msg-card {
    padding: 1rem;
  }
  .msg-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 0.5rem;
  }
  .msg-date {
    font-size: 0.8rem;
  }
  .msg-text {
    font-size: 0.9rem;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    margin-bottom: 0.5rem;
  }
  .msg-from {
    font-size: 0.85rem;
    margin-bottom: 0.4rem;
  }
  .msg-reply {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin: 0.6rem 0;
  }
  .msg-reply-sent {
    border-left: 2px solid var(--color-border);
    padding-left: 0.75rem;
    margin: 0.5rem 0;
    font-size: 0.85rem;
  }
  .msg-sent-with {
    font-size: 0.8rem;
    margin: 0.4rem 0;
  }
  .msg-sent-with dt {
    font-weight: 600;
  }
  .msg-sent-with dd {
    margin: 0 0 0.25rem;
    overflow-wrap: anywhere;
  }
  .msg-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.75rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border);
  }
  .msg-answered {
    font-size: 0.85rem;
    margin-top: 0.5rem;
  }
</style>
