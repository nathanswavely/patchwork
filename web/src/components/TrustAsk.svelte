<script>
  /**
   * The trust ask: a person asking an instance admin to be a trusted
   * contributor on an unclaimed patch, and everything that ask can then be
   * (waiting, declined and cooling down, withdrawn, answered).
   *
   * One component in two places
   * (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
   * decision 11). On the event form it is a line that opens a panel, because
   * a person halfway through an event must not be sent elsewhere to ask. On
   * the patch's own page (`page`) the form is shown at once and each state
   * is a card, the way the claim page keeps its heading and puts "Your claim
   * is open" underneath.
   *
   * The two differ in one more way. The form's panel keeps the scope picker,
   * so a person may name more patches or the whole quilt. The page asks about
   * its own patch and no other: every way into it is from a patch.
   *
   * Mounted only where the ask applies (an unclaimed patch, a person the
   * grant does not already reach), so it fetches the standing request once,
   * on mount, and not on every form load.
   */
  import { tick } from 'svelte';
  import { api } from '../lib/api.js';
  import { formatDay } from '../lib/datetime.js';
  import { navigate } from '../stores/router.svelte.js';
  import TrustScopePicker from './TrustScopePicker.svelte';

  let {
    // The patch the ask is about: { id, slug, name }.
    patch = null,
    page = false,
    // Whether the standing request has been read, and whether the open ask
    // is on offer (nothing waiting, no cooldown). Bound by the event form,
    // whose line under the absent Repeats control leads here.
    ready = $bindable(false),
    canAsk = $bindable(false),
  } = $props();

  // '' | 'pending' | 'declined' | 'approved' | 'moot' | 'withdrawn'
  let status = $state('');
  let requestScope = $state('');
  let requestNodes = $state([]);
  let canAskAgainAt = $state(null);

  let panelOpen = $state(false);
  let all = $state(false);
  let selected = $state([]);
  let message = $state('');
  let submitting = $state(false);
  let withdrawing = $state(false);
  let error = $state('');
  let rootEl = $state(null);
  const messageId = $props.id();

  // A declined request may be asked again once the cooldown passes
  // (docs/adr/2026-09-18-..., decision 7: "a person is not a word to be
  // spent"). No date at all reads as no cooldown standing in the way.
  let canAskAgain = $derived(!canAskAgainAt || new Date(canAskAgainAt) <= new Date());
  let waiting = $derived(status === 'pending');
  let coolingDown = $derived(status === 'declined' && !canAskAgain);

  // What a waiting request covers, for the page's card: withdrawing takes
  // back all of it, so nobody should withdraw blind.
  let coversAll = $derived(requestScope === 'all');
  let coversThis = $derived(coversAll || requestNodes.some((n) => n.id === patch?.id));
  let otherNames = $derived(requestNodes.filter((n) => n.id !== patch?.id).map((n) => n.name));
  let coversMore = $derived(coversAll || otherNames.length > 0);

  function nameList(names) {
    return new Intl.ListFormat('en', { style: 'long', type: 'conjunction' }).format(names);
  }

  $effect(() => {
    canAsk = ready && !waiting && !coolingDown;
  });

  function take(data) {
    status = data.request?.status || '';
    requestScope = data.request?.scope || '';
    requestNodes = data.request?.nodes || [];
    canAskAgainAt = data.can_ask_again_at || null;
  }

  async function load() {
    try {
      take(await api('users/me/trust-request'));
    } catch {
      // Left at '' — the ask still renders, which is the safe direction:
      // worst case it offers an ask that 409s.
    } finally {
      ready = true;
    }
  }
  load();

  function openPanel() {
    selected = patch ? [{ id: patch.id, slug: patch.slug, name: patch.name }] : [];
    all = false;
    message = '';
    error = '';
    panelOpen = true;
  }

  function cancelPanel() {
    panelOpen = false;
    error = '';
  }

  /**
   * Open the ask and bring it into view. For a caller elsewhere on the same
   * page: one panel and one request, so the caller leads here and does not
   * render a second.
   */
  export async function open() {
    // Reopening would clear a message already typed.
    if (!panelOpen) openPanel();
    await tick();
    rootEl?.scrollIntoView({ behavior: 'smooth', block: 'center' });
    document.getElementById(messageId)?.focus({ preventScroll: true });
  }

  async function send() {
    submitting = true;
    error = '';
    try {
      // The page names its own patch and nothing else; the panel sends
      // whatever its picker holds.
      const everywhere = !page && all;
      const nodes = page ? (patch ? [patch.id] : []) : selected.map((n) => n.id);
      const body = {
        scope: everywhere ? 'all' : 'patches',
        node_ids: everywhere ? [] : nodes,
        message: message.trim() || undefined,
      };
      take(await api('users/me/trust-request', { method: 'POST', body }));
      if (!status) status = 'pending';
      panelOpen = false;
      message = '';
    } catch (e) {
      error = e.data?.error || e.message || 'Failed to send that request';
    } finally {
      submitting = false;
    }
  }

  // Taking a waiting ask back, as a claim and a join request can be
  // (decision 12). It starts no cooldown, so the open ask is back at once.
  async function withdraw() {
    withdrawing = true;
    error = '';
    try {
      take(await api('users/me/trust-request/withdraw', { method: 'POST' }));
    } catch (e) {
      error = e.data?.error || e.message || 'Failed to withdraw that request';
    } finally {
      withdrawing = false;
    }
  }

  function go(path) {
    return (e) => {
      e.preventDefault();
      navigate(path);
    };
  }

  let suggestHref = $derived(`/events/new?node=${patch?.slug || ''}`);
  let patchHref = $derived(`/patches/${patch?.slug || ''}`);
</script>

{#if ready}
  {#if page}
    <div class="trust-ask-page" bind:this={rootEl}>
      {#if waiting}
        <div class="lt-card status-card">
          {#if coversThis}
            <h2>Your request is waiting</h2>
            <p>An instance admin will answer it. You'll be notified either way.</p>
            {#if coversAll}
              <p class="lt-muted">It asks for every unclaimed patch.</p>
            {:else if otherNames.length > 0}
              <p class="lt-muted">It also covers {nameList(otherNames)}.</p>
            {/if}
          {:else}
            <h2>You have a request waiting</h2>
            <p>It covers {nameList(otherNames)}. You can ask about this patch once it's answered.</p>
          {/if}
          {#if error}
            <p class="lt-error-text">{error}</p>
          {/if}
          <div class="lt-actions">
            <a class="lt-btn lt-btn-primary" href={suggestHref} onclick={go(suggestHref)}>Suggest an event</a>
            <button type="button" class="lt-btn lt-btn-secondary" disabled={withdrawing} onclick={withdraw}>
              {withdrawing ? 'Withdrawing…' : 'Withdraw request'}
            </button>
          </div>
          {#if coversMore}
            <p class="lt-muted status-hint">Withdrawing takes back the whole request.</p>
          {/if}
        </div>
      {:else if coolingDown}
        <div class="lt-card status-card">
          <h2>Your last request was declined</h2>
          <p>You can ask again on {formatDay(canAskAgainAt)}.</p>
          <div class="lt-actions">
            <a class="lt-btn lt-btn-primary" href={suggestHref} onclick={go(suggestHref)}>Suggest an event</a>
          </div>
        </div>
      {:else}
        <div class="field">
          <label class="lt-label" for={messageId}>Why (optional)</label>
          <textarea
            class="lt-field"
            id={messageId}
            rows="3"
            placeholder="I book shows at three venues here."
            bind:value={message}
            disabled={submitting}
          ></textarea>
        </div>
        {#if error}
          <p class="lt-error-text">{error}</p>
        {/if}
        <div class="lt-actions">
          <button type="button" class="lt-btn lt-btn-primary" disabled={submitting} onclick={send}>
            {submitting ? 'Sending…' : 'Send request'}
          </button>
          <a class="lt-btn lt-btn-secondary" href={patchHref} onclick={go(patchHref)}>Back</a>
        </div>
      {/if}
    </div>
  {:else}
    <div class="trust-ask" bind:this={rootEl}>
      {#if waiting}
        <p class="lt-muted trust-line">
          Your request to be a trusted contributor is waiting for an admin.
          <button type="button" class="link-button trust-ask-btn" disabled={withdrawing} onclick={withdraw}>Withdraw request.</button>
        </p>
        {#if error}
          <p class="lt-error-text">{error}</p>
        {/if}
      {:else if coolingDown}
        <p class="lt-muted">Your last request was declined. You can ask again on {formatDay(canAskAgainAt)}.</p>
      {:else if panelOpen}
        <div class="trust-panel">
          <TrustScopePicker
            bind:all
            bind:selected
            disabled={submitting}
            label="Where"
          />
          <div class="field">
            <label class="lt-label" for={messageId}>Why (optional)</label>
            <textarea
              class="lt-field"
              id={messageId}
              rows="2"
              placeholder="I book shows at three venues here."
              bind:value={message}
              disabled={submitting}
            ></textarea>
          </div>
          {#if error}
            <p class="lt-error-text">{error}</p>
          {/if}
          <div class="lt-actions field-actions">
            <button
              type="button"
              class="lt-btn lt-btn-primary lt-btn-sm"
              disabled={submitting}
              onclick={send}
            >{submitting ? 'Sending…' : 'Send request'}</button>
            <button
              type="button"
              class="lt-btn lt-btn-secondary lt-btn-sm"
              disabled={submitting}
              onclick={cancelPanel}
            >Cancel</button>
          </div>
        </div>
      {:else}
        <p class="lt-muted trust-line">
          An instance admin reviews events on unclaimed patches. Add them often?
          <button type="button" class="link-button trust-ask-btn" onclick={openPanel}>Ask to be a trusted contributor.</button>
        </p>
      {/if}
    </div>
  {/if}
{/if}

<style>
  .trust-ask {
    margin-top: 0.5rem;
  }

  .trust-line {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
  }

  .trust-ask-btn {
    padding: 0;
    border: none;
    background: none;
    font: inherit;
    font-size: inherit;
    color: var(--color-primary);
    cursor: pointer;
    text-decoration: underline;
  }

  .trust-panel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem;
    margin-top: 0.25rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }

  .trust-ask-page .field {
    margin-bottom: 1.25rem;
  }

  .status-card {
    margin-top: 1rem;
  }

  .status-card h2 {
    font-size: 1.1rem;
    margin: 0 0 0.4rem;
  }

  .status-card p {
    margin: 0 0 0.75rem;
  }

  .status-card .status-hint {
    margin: 0.75rem 0 0;
    font-size: 0.9rem;
  }
</style>
