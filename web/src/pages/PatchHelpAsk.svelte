<script>
  // "Ask for a hand": where a member asks their patch for help
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
  // One read says what they may ask for: the help types that take requests,
  // each with its "Before you ask", and the patch's areas. A coordinator
  // reviews what is sent. Under the form are the requests they have made.
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import GlimpseRow from '../components/GlimpseRow.svelte';
  import HelpRequestForm from '../components/HelpRequestForm.svelte';
  import { askingFromPayload, createdRequests, requestBody, rowDetail, stateWord } from '../lib/helpRequests.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  let asking = $state(null);
  let asked = $state([]);
  let failed = $state(false);
  let refused = $state(false);
  let saving = $state(false);
  // Remounts the form, blank, after a request is sent.
  let round = $state(0);
  let loadedFor = '';

  $effect(() => {
    if (!slug || slug === loadedFor) return;
    loadedFor = slug;
    asking = null;
    asked = [];
    load(slug);
  });

  async function load(forSlug) {
    failed = false;
    refused = false;
    try {
      const data = askingFromPayload(await api(`nodes/${forSlug}/help/asking`));
      if (forSlug !== slug) return;
      asking = data;
      readAsked(forSlug);
    } catch (e) {
      if (forSlug !== slug) return;
      if (e.status === 403 || e.status === 404) refused = true;
      else failed = true;
    }
  }

  async function readAsked(forSlug) {
    try {
      const data = await api(`nodes/${forSlug}/help/requests/mine`);
      if (forSlug === slug) asked = data?.asked || [];
    } catch {
      // The form still works without the list under it.
    }
  }

  async function send(draft) {
    if (saving) return;
    saving = true;
    try {
      const made = createdRequests(await api(`nodes/${slug}/help/requests`, { method: 'POST', body: requestBody(draft) }));
      showToast('Sent', 'success');
      if (made.length === 1) {
        navigate(`/patches/${slug}/help/${made[0].id}`);
        return;
      }
      round += 1;
      readAsked(slug);
    } catch (e) {
      showToast(e.message || 'Could not send', 'error');
    } finally {
      saving = false;
    }
  }

  function detail(item) {
    const rest = rowDetail(item, node?.timezone);
    return rest ? `${stateWord(item.state)} · ${rest}` : stateWord(item.state);
  }
</script>

<div class="lt-fade-in page">
  {#if refused}
    <p class="lt-muted">This is for members of the patch.</p>
  {:else if failed}
    <p class="lt-error-text">Could not load this.</p>
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(slug)}>Try again</button>
  {:else if !asking}
    <p class="lt-muted">Loading...</p>
  {:else}
    <h2 class="title">Ask for a hand</h2>

    {#if asking.kinds.length === 0}
      <p class="lt-muted">Nothing to ask for right now.</p>
    {:else}
      {#key round}
        <HelpRequestForm mode="ask" kinds={asking.kinds} areas={asking.areas} {saving} onsubmit={send} />
      {/key}
    {/if}

    {#if asked.length > 0}
      <h3 class="sub">Your requests</h3>
      <ul class="rows lt-card">
        {#each asked as item (item.id)}
          <li>
            <GlimpseRow href={`/patches/${slug}/help/${item.id}`} title={item.kind_name} detail={detail(item)} />
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

<style>
  .page { max-width: 36rem; }
  .title { font-size: 1.2rem; margin: 0 0 0.75rem; }
  .sub { font-size: 1rem; margin: 1.5rem 0 0.5rem; }

  .rows {
    list-style: none;
    margin: 0;
    padding: 0.35rem;
  }

  .rows li + li { border-top: 1px solid var(--color-border); }
</style>
