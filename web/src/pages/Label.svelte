<script>
  /**
   * The Label (docs/adr/023): the quilt's public statement of how it is
   * run and paid for. Readable logged out — its most important reader has
   * no account yet.
   *
   * Solo-first layout: one steward and the page opens with their face and
   * their own words; more and it opens with the roster. Same data, the
   * layout just leads with whoever is smallest in number.
   */
  import { Coffee, ChatCircleText, Scissors, Clock } from 'phosphor-svelte';
  import { tick } from 'svelte';
  import { navigate, getQuery, isSafeRedirectPath } from '../stores/router.svelte.js';
  import { api } from '../lib/api.js';
  import { isLoggedIn } from '../stores/auth.svelte.js';
  import { LABEL_MESSAGE_TOPICS } from '../lib/labelMessage.js';
  import { getInstanceName } from '../stores/quilt.svelte.js';
  import { getLabel, loadLabel, formatMoney } from '../stores/label.svelte.js';
  import MarkdownRenderer from '../components/MarkdownRenderer.svelte';
  import Skeleton from '../components/Skeleton.svelte';

  let instanceName = $derived(getInstanceName());
  let label = $derived(getLabel());
  let loading = $state(true);

  $effect(() => {
    loadLabel(true).finally(() => { loading = false; });
  });

  let stewards = $derived(label?.stewards || []);
  let solo = $derived(stewards.length === 1);
  let items = $derived(label?.cost_items || []);

  function periodWord(p) {
    return p === 'yearly' ? '/year' : '/month';
  }

  // The form (docs/adr/2026-12-02-the-label-takes-a-message.md). The page
  // value, the version and the browser are attached only to "broken", and
  // are listed above Send so the sender sees what goes.
  let topic = $state('');
  let body = $state('');
  let replyTo = $state('');
  let website = $state('');
  let pageValue = $state('/label');
  let sending = $state(false);
  let sent = $state(false);
  let sendError = $state('');
  let formEl = $state();
  let messageEl = $state();

  const MAX_BODY = 4000;
  let signedIn = $derived(isLoggedIn());
  let left = $derived(MAX_BODY - body.length);
  let canSend = $derived(topic !== '' && body.trim() !== '' && !sending);
  let userAgent = typeof navigator !== 'undefined' ? navigator.userAgent : '';

  // /label?write=broken&from=%2Fpatches%2Ffoo. `from` is taken only when it
  // is a path on this site, so the page value cannot be made to say
  // anything else.
  let appliedQuery = '';
  $effect(() => {
    const q = getQuery();
    const key = q.toString();
    if (loading || !label?.published || key === appliedQuery) return;
    appliedQuery = key;
    const write = q.get('write');
    if (!LABEL_MESSAGE_TOPICS.some((t) => t.value === write)) return;
    topic = write;
    const from = q.get('from') || '';
    pageValue = isSafeRedirectPath(from) ? from.slice(0, 300) : '/label';
    tick().then(() => {
      formEl?.scrollIntoView({ behavior: 'smooth', block: 'start' });
      messageEl?.focus({ preventScroll: true });
    });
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
</script>

<svelte:head>
  <title>The Label | {instanceName}</title>
</svelte:head>

<div class="label-page lt-fade-in">
  {#if loading}
    <Skeleton lines={8} />
  {:else if !label?.published}
    <div class="label-empty">
      <h1>No Label yet</h1>
      <p class="lt-muted">
        Nobody has written this quilt's Label yet.
      </p>
    </div>
  {:else}
    <header class="label-header">
      <p class="label-kicker">The Label</p>
      <h1>How {instanceName} is run</h1>
      <p class="label-sub lt-muted">
        Quilts carry a label on the back that says who made them and when.
        This is ours.
      </p>
    </header>

    <!-- Stewards: solo leads with the person, plural leads with the roster -->
    <section class="stewards" class:solo>
      {#each stewards as s (s.username)}
        <a
          class="steward-card"
          href={`/users/${s.username}`}
          onclick={(e) => { e.preventDefault(); navigate(`/users/${s.username}`); }}
        >
          <span class="lt-avatar steward-avatar">
            {#if s.avatar_url}
              <img src={s.avatar_url} alt="" />
            {:else}
              {(s.display_name || s.username || '?')[0].toUpperCase()}
            {/if}
          </span>
          <span class="steward-meta">
            <span class="steward-name">{s.display_name || `@${s.username}`}</span>
            <span class="steward-handle lt-muted">@{s.username}</span>
            {#if s.blurb}<span class="steward-blurb">{s.blurb}</span>{/if}
          </span>
        </a>
      {/each}
    </section>

    <!-- Write to the people who run this quilt (docs/adr/2026-12-02-the-label-takes-a-message.md). -->
    <section class="write" bind:this={formEl} id="write">
      <h2>Write to the people who run this quilt</h2>
      {#if sent}
        <p class="write-sent" role="status">Sent. The people who run this quilt will see it.</p>
        <button type="button" class="lt-btn lt-btn-secondary" onclick={writeAnother}>Write another</button>
      {:else}
        <p class="lt-muted write-sub">
          {#if signedIn}
            It goes to this quilt's admins. They can't reply inside Patchwork.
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
                <dt>This quilt's version</dt><dd>{label.version}</dd>
                <dt>Your browser</dt><dd>{userAgent}</dd>
              </dl>
            </div>
          {/if}
          {#if sendError}<p class="write-error" role="alert">{sendError}</p>{/if}
          <button type="submit" class="lt-btn lt-btn-primary" disabled={!canSend}>Send</button>
        </form>
      {/if}
    </section>

    {#if label.prose}
      <section class="label-prose">
        <MarkdownRenderer content={label.prose} />
      </section>
    {/if}

    <!-- What this runs on. Ungated: the software is a material whether or
         not the stewards have typed in what the services cost. -->
    <section class="costs">
      <h2>What this runs on</h2>
      {#if items.length > 0}
        {#if label.stale}
          <div class="stale-banner">
            <Clock size={16} weight="duotone" />
            <span>
              These figures haven't been reviewed since {label.stated_on}.
              They may be out of date.
            </span>
          </div>
        {/if}
        <ul class="cost-list">
          {#each items as item (item.id)}
            <li class="cost-item">
              <div class="cost-line">
                <span class="cost-service">{item.service}</span>
                {#if item.purpose}<span class="cost-purpose lt-muted">{item.purpose}</span>{/if}
                <span class="cost-amount">
                  {formatMoney(item.amount_minor, label.currency)}{periodWord(item.period)}
                </span>
              </div>
              {#if item.why}<p class="cost-why">{item.why}</p>{/if}
            </li>
          {/each}
        </ul>
        <div class="cost-total">
          <span>About {formatMoney(label.total_monthly_minor, label.currency)}/month to keep running</span>
          <span class="cost-honesty lt-muted">The stewards typed these numbers in themselves. Nobody audits this.</span>
        </div>
      {/if}
      {#if label.version}
        <p class="runs-on-version lt-muted">Running Patchwork {label.version}.</p>
      {/if}
      <!-- The two cross-quilt capabilities, each stated in both directions
           (docs/adr/061). Derived from config on the server, like the
           version above them — materials, not settings. Federation is
           whether this quilt can be followed; multi-quilt is whether it can
           be read. They are independent, so each gets its own line. -->
      <p class="runs-on-version lt-muted">
        {#if label.federation}
          Federating. Public patches here can be followed from Mastodon and
          other ActivityPub sites.
        {:else}
          Not federating. Patches here can't be followed from other sites.
        {/if}
      </p>
      <p class="runs-on-version lt-muted">
        {#if label.multi_quilt}
          Readable by other quilts. Their sites can show this quilt's public
          patches and events alongside their own.
        {:else}
          Not readable by other quilts. They can link here, but people have
          to follow the link to see anything.
        {/if}
      </p>
    </section>

    <!-- Support & feedback -->
    {#if label.support_url || label.feedback_url}
      <section class="label-links">
        {#if label.support_url}
          <a class="lt-btn lt-btn-primary" href={label.support_url} target="_blank" rel="noopener">
            <Coffee size={16} weight="duotone" /> Support this quilt
          </a>
        {/if}
        {#if label.feedback_url}
          <a class="lt-btn lt-btn-secondary" href={label.feedback_url} target="_blank" rel="noopener">
            <ChatCircleText size={16} weight="duotone" /> Send feedback
          </a>
        {/if}
      </section>
    {/if}

    <!-- The paired AI page (docs/adr/2026-10-20-the-site-says-where-ai-is.md). -->
    <p class="lt-muted">
      <a href="/ai" onclick={(e) => { e.preventDefault(); navigate('/ai'); }}>Where AI is used on this quilt</a>
    </p>

    {#if label.seamripped_from_name}
      <p class="seamripped-from lt-muted">
        Seamripped from
        {#if label.seamripped_from_url}
          <a href={label.seamripped_from_url} target="_blank" rel="noopener">{label.seamripped_from_name}</a>{:else}{label.seamripped_from_name}{/if}.
        This quilt started as a fork of it.
      </p>
    {/if}

    <!-- The door. Knowing what a quilt is made of is what makes leaving
         actionable — the Label always says where the exit is. -->
    <section class="the-door">
      <h2><Scissors size={18} weight="duotone" /> If you don't like how this is run</h2>
      <p>
        Real people run this, and real people sometimes run things poorly, so the exit is built in. Any member can export what they can already see and start the community over somewhere else, under different stewards.
      </p>
      {#if label.federation}
        <!-- docs/adr/060: ap_followers and ap_id stay behind on a seamrip,
             so the community travels and its audience does not. Only worth
             saying where there is an audience to lose. -->
        <p class="door-cost lt-muted">
          Only the community travels: members, events, charters, and the threads between patches. This quilt's addresses do not. A patch that leaves keeps its people and starts over with the followers it had on other sites.
        </p>
      {/if}
    </section>
  {/if}
</div>

<style>
  /* No horizontal padding: .social-main owns the gutter (docs/adr/038).
     This page's own 20px used to stack on top of it, which cost 40px of
     measure on a phone. */
  .label-page {
    max-width: var(--pw-measure);
    margin: 0 auto;
    padding: 32px 0 64px;
  }

  .label-empty {
    text-align: center;
    padding: 64px 0;
  }

  .label-header {
    margin-bottom: 24px;
  }
  .label-kicker {
    font-size: 0.75rem;
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--color-primary);
    margin: 0 0 4px;
  }
  .label-header h1 {
    margin: 0 0 4px;
    font-size: 1.6rem;
  }
  .label-sub {
    margin: 0;
    font-size: 0.9rem;
  }

  /* Stewards */
  .stewards {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    margin-bottom: 24px;
  }
  .steward-card {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 10px 14px;
    border: 1px solid var(--color-border);
    border-radius: 10px;
    background: var(--color-surface);
    text-decoration: none;
    color: var(--color-text);
    min-width: 0;
  }
  .steward-card:hover {
    border-color: var(--color-primary);
  }
  /* Solo: the card becomes the page's opening — bigger, full width. */
  .stewards.solo .steward-card {
    width: 100%;
    padding: 16px 18px;
  }
  .steward-avatar {
    --lt-avatar-size: 40px;
    background: var(--color-overlay);
    color: var(--color-text);
    font-weight: 700;
  }
  .stewards.solo .steward-avatar {
    --lt-avatar-size: 56px;
  }
  .steward-meta {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .steward-name {
    font-weight: 600;
  }
  .steward-handle {
    font-size: 0.8rem;
  }
  .steward-blurb {
    font-size: 0.85rem;
    margin-top: 2px;
  }

  .label-prose {
    margin-bottom: 28px;
  }

  /* The form */
  .write {
    margin-bottom: 28px;
  }
  .write h2 {
    font-size: 1.05rem;
    margin: 0 0 6px;
  }
  .write-sub {
    font-size: 0.9rem;
    margin: 0 0 12px;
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
  .write-sent {
    margin: 0 0 12px;
    font-weight: 600;
  }

  /* Costs */
  /* The door draws a dashed rule directly above itself, and this section
     had no bottom margin — the last "materials" line sat right on it.
     24px matches .label-links and .label-prose above. */
  .costs {
    margin-bottom: 24px;
  }
  .costs h2,
  .the-door h2 {
    font-size: 1.05rem;
    margin: 0 0 10px;
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .stale-banner {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    border-radius: 8px;
    background: var(--color-overlay);
    border: 1px solid var(--color-border);
    font-size: 0.85rem;
    margin-bottom: 12px;
  }
  .cost-list {
    list-style: none;
    margin: 0 0 12px;
    padding: 0;
    border: 1px solid var(--color-border);
    border-radius: 10px;
    background: var(--color-surface);
    overflow: hidden;
  }
  .cost-item {
    padding: 10px 14px;
  }
  .cost-item + .cost-item {
    border-top: 1px solid var(--color-border);
  }
  .cost-line {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }
  .cost-service {
    font-weight: 600;
  }
  .cost-purpose {
    font-size: 0.85rem;
  }
  .cost-amount {
    margin-left: auto;
    font-variant-numeric: tabular-nums;
    font-weight: 600;
    white-space: nowrap;
  }
  .cost-why {
    margin: 4px 0 0;
    font-size: 0.85rem;
    color: var(--color-text-muted, var(--color-text));
    opacity: 0.85;
  }
  .cost-total {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-weight: 600;
    margin-bottom: 24px;
  }
  .cost-honesty {
    font-size: 0.8rem;
    font-weight: 400;
  }

  .runs-on-version {
    font-size: 0.8rem;
    margin: 12px 0 0;
  }

  .label-links {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    margin-bottom: 24px;
  }
  .label-links .lt-btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .seamripped-from {
    font-size: 0.85rem;
    margin: 0 0 24px;
  }

  .the-door {
    border-top: 1px dashed var(--color-border);
    padding-top: 20px;
  }
  .the-door p {
    margin: 0;
    font-size: 0.9rem;
    line-height: 1.6;
  }
  /* Outranks `.the-door p { margin: 0 }`, which would otherwise run the
     two paragraphs together. */
  .the-door .door-cost {
    margin-top: 10px;
  }
</style>
