<script>
  // One request for help, as much of it as this reader may hold
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
  //
  // The server says which view the reader has and which acts will work
  // (`view`, `can`), and the page offers only those: the person it is for
  // confirms or withdraws, a coordinator reviews and chooses who helps, a
  // volunteer accepts and says it was given. A volunteer who has not
  // accepted is sent no name, contact or address, so none is shown. How to
  // reach a volunteer is shown where the server sent it: to a coordinator,
  // and to the person it is for once that volunteer accepted.
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { getParams, navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { CaretLeft } from 'phosphor-svelte';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import Modal from '../components/Modal.svelte';
  import {
    MAX_DECLINE_MESSAGE, helperWord, peopleToChoose, placesTaken, sameIds, stateWord, whenWords, whoFor,
  } from '../lib/helpRequests.js';
  import { contactLine } from '../lib/helpContact.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);
  let id = $derived(getParams().id || '');

  let request = $state(null);
  let failed = $state(false);
  let missing = $state(false);
  let busy = $state(false);
  // The people ticked to be on it, while a coordinator is choosing.
  let chosen = $state([]);
  let declining = $state(false);
  let message = $state('');

  $effect(() => {
    if (id) load(id);
  });

  function take(data) {
    request = data;
    chosen = (data?.helpers || []).map((h) => h.user_id);
  }

  async function load(asked) {
    request = null;
    failed = false;
    missing = false;
    try {
      const data = await api(`help/requests/${asked}`);
      if (asked === id) take(data);
    } catch (e) {
      if (asked !== id) return;
      if (e.status === 404) missing = true;
      else failed = true;
    }
  }

  async function act(path, options = {}, done = 'Saved') {
    if (busy) return;
    busy = true;
    try {
      take(await api(`help/requests/${id}/${path}`, { method: 'POST', ...options }));
      showToast(done, 'success');
      return true;
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
      return false;
    } finally {
      busy = false;
    }
  }

  async function decline() {
    if (await act('review', { body: { action: 'decline', message: message.trim() } }, 'Declined')) {
      declining = false;
      message = '';
    }
  }

  function toggle(userId, on) {
    chosen = on ? [...chosen, userId] : chosen.filter((u) => u !== userId);
  }

  let can = $derived(request?.can || {});
  let who = $derived(whoFor(request, node?.name || ''));
  let when = $derived(whenWords(request, node?.timezone));
  let people = $derived(can.assign ? peopleToChoose(request) : []);
  let onIt = $derived((request?.helpers || []).map((h) => h.user_id));
  let choiceChanged = $derived(!sameIds(chosen, onIt));
  // Where "back" leads: a coordinator to the list, anybody else to the
  // requests that are theirs.
  let back = $derived(
    request?.view === 'coordinating'
      ? { href: `/patches/${slug}/lend-a-hand/requests`, label: 'Requests' }
      : request?.view === 'own'
        ? { href: `/patches/${slug}/ask-for-a-hand`, label: 'Ask for a hand' }
        : { href: `/patches/${slug}/lend-a-hand/yours`, label: 'Your help' }
  );
</script>

<div class="lt-fade-in page">
  {#if missing}
    <p class="lt-muted">Not found.</p>
  {:else if failed}
    <p class="lt-error-text">Could not load this.</p>
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(id)}>Try again</button>
  {:else if !request}
    <p class="lt-muted">Loading...</p>
  {:else}
    <a href={back.href} class="lt-btn lt-btn-ghost lt-btn-sm back" onclick={(e) => { e.preventDefault(); navigate(back.href); }}>
      <CaretLeft size={14} weight="bold" /> {back.label}
    </a>

    <div class="lt-card card">
      <div class="head">
        <h2 class="title">{request.kind_name}</h2>
        <span class="lt-tag">{stateWord(request.state)}</span>
      </div>

      {#if request.erased}
        <p class="lt-muted">The details were removed.</p>
      {:else}
        <dl class="facts">
          {#if who}
            <dt>For</dt>
            <dd>
              {who}
              {#if request.recipient?.contact}<span class="lt-muted">{' · '}{contactLine(request.recipient)}</span>{/if}
            </dd>
          {/if}
          {#if when}
            <dt>When</dt>
            <dd>{when}</dd>
          {/if}
          <dt>Area</dt>
          <dd>{request.area_name || 'Not sure'}</dd>
          {#if request.address}
            <dt>Address</dt>
            <dd>{request.address}</dd>
          {/if}
          {#if request.hands_wanted > 1}
            <dt>People needed</dt>
            <dd>{request.hands_wanted}</dd>
          {/if}
        </dl>

        {#if request.description}
          <p class="description">{request.description}</p>
        {/if}

        {#if request.declined_message}
          <p class="said"><span class="lt-muted">Declined:</span> {request.declined_message}</p>
        {/if}
      {/if}

      {#if can.assign}
        <h3 class="sub">Who helps</h3>
        {#if people.length === 0}
          <p class="lt-muted">No approved volunteers for this.</p>
        {:else}
          <p class="lt-muted count">{placesTaken(request)} of {request.hands_wanted} accepted</p>
          <ul class="people">
            {#each people as person (person.user_id)}
              <li class="person">
                <label class="pick">
                  <input
                    type="checkbox"
                    checked={chosen.includes(person.user_id)}
                    disabled={busy}
                    onchange={(e) => toggle(person.user_id, e.currentTarget.checked)}
                  />
                  <span class="who">
                    <span class="name">{person.display_name}</span>
                    {#if person.contact}<span class="lt-muted reach">{contactLine(person)}</span>{/if}
                  </span>
                </label>
                <span class="tags">
                  {#if person.on}<span class="lt-tag">{helperWord(person)}</span>{/if}
                  {#if person.quieted}<span class="lt-tag">Notifications off</span>{/if}
                </span>
              </li>
            {/each}
          </ul>
          <div class="lt-actions">
            <button
              type="button"
              class="lt-btn lt-btn-primary lt-btn-sm"
              disabled={busy || !choiceChanged}
              onclick={() => act('helpers', { method: 'PUT', body: { user_ids: chosen } })}
            >
              Save
            </button>
          </div>
        {/if}
      {:else if request.helpers?.length}
        <h3 class="sub">Who helps</h3>
        <ul class="people">
          {#each request.helpers as person (person.user_id)}
            <li class="person">
              <span class="who">
                <span class="name">{person.display_name}</span>
                {#if person.contact}<span class="lt-muted reach">{contactLine(person)}</span>{/if}
              </span>
              <span class="lt-tag">{helperWord(person)}</span>
            </li>
          {/each}
        </ul>
      {/if}

      <div class="lt-actions acts">
        {#if can.review}
          <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" disabled={busy} onclick={() => act('review', { body: { action: 'open' } }, 'Opened')}>
            Open
          </button>
        {/if}
        {#if can.accept}
          <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" disabled={busy} onclick={() => act('accept', {}, 'Accepted')}>
            Accept
          </button>
        {/if}
        {#if can.mark_given && !request.my_help?.given}
          <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" disabled={busy} onclick={() => act('given')}>
            Mark as given
          </button>
        {/if}
        {#if can.confirm}
          <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" disabled={busy} onclick={() => act('confirm')}>
            Mark completed
          </button>
        {/if}
        {#if can.not_done}
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" disabled={busy} onclick={() => act('not-done')}>
            It was not done
          </button>
        {/if}
        {#if can.decline_offer}
          <ConfirmAction
            label={request.my_help?.accepted ? 'Step back' : 'Decline'}
            prompt="The coordinator is told."
            confirmLabel={request.my_help?.accepted ? 'Step back' : 'Decline'}
            disabled={busy}
            onConfirm={() => act('decline', {}, 'Saved')}
          />
        {/if}
        {#if can.decline}
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" disabled={busy} onclick={() => { declining = true; }}>
            Decline
          </button>
        {/if}
        {#if can.withdraw}
          <ConfirmAction
            label="Withdraw"
            prompt="Anyone helping is told."
            confirmLabel="Withdraw"
            variant="danger"
            disabled={busy}
            onConfirm={() => act('withdraw', {}, 'Withdrawn')}
          />
        {/if}
      </div>
    </div>
  {/if}
</div>

<Modal open={declining} label="Decline" onClose={() => { declining = false; }}>
  <h3 class="sub">Decline</h3>
  <label class="lt-label">
    Message
    <textarea class="lt-field" rows="3" maxlength={MAX_DECLINE_MESSAGE} bind:value={message}></textarea>
  </label>
  <div class="lt-actions">
    <button type="button" class="lt-btn lt-btn-danger" disabled={busy} onclick={decline}>Decline</button>
    <button type="button" class="lt-btn lt-btn-secondary" onclick={() => { declining = false; }}>Cancel</button>
  </div>
</Modal>

<style>
  .page { max-width: 44rem; }
  .back { margin-bottom: 0.5rem; }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  .title { font-size: 1.2rem; margin: 0; overflow-wrap: anywhere; }
  .sub { font-size: 1rem; margin: 0.25rem 0 0; }

  .facts {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 0.3rem 1rem;
    margin: 0;
    font-size: 0.92rem;
  }

  .facts dt { color: var(--color-text-muted); }
  .facts dd { margin: 0; overflow-wrap: anywhere; }

  .description { margin: 0; white-space: pre-line; overflow-wrap: anywhere; }
  .said { margin: 0; white-space: pre-line; overflow-wrap: anywhere; }
  .count { margin: 0; font-size: 0.88rem; }

  .people {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  .person {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.4rem 0.75rem;
    padding: 0.45rem 0;
    border-top: 1px solid var(--color-border);
  }

  .pick { display: flex; align-items: center; gap: 0.5rem; }
  .name { font-weight: 500; overflow-wrap: anywhere; }
  .who { display: flex; flex-direction: column; min-width: 0; }
  .reach { font-size: 0.88rem; overflow-wrap: anywhere; }
  .tags { display: flex; flex-wrap: wrap; gap: 0.3rem; }

  .acts:empty { display: none; }
</style>
