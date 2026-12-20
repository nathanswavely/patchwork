<script>
  /**
   * Feedback (docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md): a
   * message to the people who run this quilt, written here and read in the
   * admins' queue (docs/adr/2026-12-02-the-label-takes-a-message.md). It is
   * the quilt's, not the Label's: it works whether or not a Label is
   * published, and is linked from every page's footer as well as from the
   * Label. Open to anyone, signed in or not.
   *
   * A quilt that also takes feedback in public (the Label's feedback link,
   * usually an issue tracker) is offered under the form as the other way,
   * never beside it as a second button nobody can choose between.
   */
  import { tick } from 'svelte';
  import { getQuery, isSafeRedirectPath } from '../stores/router.svelte.js';
  import { api } from '../lib/api.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { LABEL_MESSAGE_TOPICS } from '../lib/labelMessage.js';
  import { getInstanceName } from '../stores/quilt.svelte.js';
  import { getLabel, loadLabel } from '../stores/label.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import { httpHref, linkHost } from '../lib/links.js';

  let instanceName = $derived(getInstanceName());
  let label = $derived(getLabel());
  let loading = $state(true);

  $effect(() => {
    loadLabel(true).finally(() => { loading = false; });
  });

  // The page value, the version and the browser are attached only to
  // "broken", and are listed above Send so the sender sees what goes.
  let topic = $state('');
  let body = $state('');
  let replyTo = $state('');
  let website = $state('');
  let pageValue = $state('/feedback');
  let sending = $state(false);
  let sent = $state(false);
  let sendError = $state('');
  let messageEl = $state();

  const MAX_BODY = 4000;
  let signedIn = $derived(isLoggedIn());
  let left = $derived(MAX_BODY - body.length);
  let canSend = $derived(topic !== '' && body.trim() !== '' && !sending);
  let userAgent = typeof navigator !== 'undefined' ? navigator.userAgent : '';

  // /feedback?topic=broken&from=%2Fpatches%2Ffoo. `from` is taken only
  // when it is a path on this site, so the page value cannot be made to say
  // anything else.
  let appliedQuery = '';
  $effect(() => {
    const q = getQuery();
    const key = q.toString();
    if (loading || key === appliedQuery) return;
    appliedQuery = key;
    const from = q.get('from') || '';
    if (isSafeRedirectPath(from)) pageValue = from.slice(0, 300);
    const t = q.get('topic');
    if (!LABEL_MESSAGE_TOPICS.some((x) => x.value === t)) return;
    topic = t;
    tick().then(() => messageEl?.focus());
  });

  async function send(e) {
    e.preventDefault();
    if (!canSend) return;
    sending = true;
    sendError = '';
    const payload = { topic, body: body.trim(), website };
    if (!signedIn && replyTo.trim()) payload.reply_to = replyTo.trim();
    if (topic === 'broken') {
      payload.page = pageValue;
      payload.client = userAgent;
    }
    try {
      await api('label/message', { method: 'POST', body: payload });
      sent = true;
    } catch (err) {
      sendError = err.status === 429
        ? 'Too many messages from here just now. Try again in a while.'
        : (err.message && err.data?.error ? err.message : "That didn't send. Try again.");
    } finally {
      sending = false;
    }
  }

  function writeAnother() {
    topic = '';
    body = '';
    replyTo = '';
    website = '';
    sendError = '';
    sent = false;
  }

  // The public way, if this quilt has one. Named by its host so the reader
  // knows where they are going before they leave.
  let publicHref = $derived(httpHref(label?.feedback_url || ''));
  let publicHost = $derived(publicHref ? linkHost(publicHref) : '');
</script>

<svelte:head>
  <title>Feedback | {instanceName}</title>
</svelte:head>

<div class="write-page lt-fade-in">
  {#if loading}
    <Skeleton lines={6} />
  {:else}
    <section class="write" id="write">
      <h1>Send feedback</h1>
      {#if sent}
        <p class="write-sent" role="status">Sent. The people who run this quilt will see it.</p>
        <button type="button" class="lt-btn lt-btn-secondary" onclick={writeAnother}>Write another</button>
      {:else}
        <p class="lt-muted write-sub">
          {#if signedIn}
            It goes to this quilt's admins. They can send you one answer, as a notification.
          {:else}
            It goes to this quilt's admins. They can't reply here, so leave an address if you want an answer.
          {/if}
        </p>
        <form onsubmit={send}>
          <label class="write-field">
            <span>What is it about?</span>
            <select class="lt-field" bind:value={topic}>
              <option value="" disabled>Choose one</option>
              {#each LABEL_MESSAGE_TOPICS as t (t.value)}
                <option value={t.value}>{t.label}</option>
              {/each}
            </select>
          </label>
          <label class="write-field">
            <span>Your message</span>
            <textarea class="lt-field" rows="6" maxlength="4000" bind:value={body} bind:this={messageEl}></textarea>
            {#if left < 200}
              <span class="write-count lt-muted">{left} left</span>
            {/if}
          </label>
          {#if !signedIn}
            <label class="write-field">
              <span>An address to answer you at (optional)</span>
              <input class="lt-field" type="email" autocomplete="email" bind:value={replyTo} />
            </label>
          {/if}
          <div class="write-trap" aria-hidden="true">
            <label>Website <input type="text" name="website" tabindex="-1" autocomplete="off" bind:value={website} /></label>
          </div>
          {#if topic === 'broken'}
            <div class="write-attached">
              <h3>Sent with your message</h3>
              <dl>
                <dt>The page you were on</dt><dd>{pageValue}</dd>
                <dt>This quilt's version</dt><dd>{label?.version}</dd>
                <dt>Your browser</dt><dd>{userAgent}</dd>
              </dl>
            </div>
          {/if}
          {#if sendError}<p class="write-error" role="alert">{sendError}</p>{/if}
          <button type="submit" class="lt-btn lt-btn-primary" disabled={!canSend}>Send</button>
        </form>
      {/if}
      {#if publicHref && publicHost}
        <p class="write-public lt-muted">
          Rather say it in public? This quilt also takes feedback at
          <a href={publicHref} target="_blank" rel="noopener">{publicHost}</a>.
        </p>
      {/if}
    </section>
  {/if}
</div>

<style>
  /* No horizontal padding: .social-main owns the gutter (docs/adr/038). */
  .write-page {
    max-width: var(--pw-measure);
    margin: 0 auto;
    padding: 32px 0 64px;
  }

  .write h1 {
    font-size: 1.6rem;
    margin: 0 0 6px;
  }
  .write-sub {
    font-size: 0.9rem;
    margin: 0 0 16px;
  }
  .write-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 0.85rem;
    font-weight: 600;
    margin-bottom: 12px;
  }
  .write-field :global(.lt-field) {
    font-weight: 400;
    width: 100%;
  }
  .write-count {
    font-size: 0.8rem;
    font-weight: 400;
  }
  /* Off the page, not display:none: a bot that fills every input still
     finds it, and a person or a screen reader never does. */
  .write-trap {
    position: absolute;
    left: -10000px;
    top: auto;
    width: 1px;
    height: 1px;
    overflow: hidden;
  }
  .write-attached {
    border: 1px solid var(--color-border);
    border-radius: 8px;
    background: var(--color-surface);
    padding: 10px 14px;
    margin-bottom: 12px;
    font-size: 0.85rem;
  }
  .write-attached h3 {
    font-size: 0.85rem;
    margin: 0 0 6px;
  }
  .write-attached dl {
    margin: 0;
  }
  .write-attached dt {
    font-weight: 600;
  }
  .write-attached dd {
    margin: 0 0 6px;
    overflow-wrap: anywhere;
  }
  .write-error {
    color: var(--color-error);
    font-size: 0.85rem;
    margin: 0 0 12px;
  }
  .write-public {
    font-size: 0.85rem;
    margin: 20px 0 0;
  }
  .write-sent {
    margin: 0 0 12px;
    font-weight: 600;
  }
</style>
