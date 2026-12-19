<script>
  // A request a coordinator takes down: for somebody who phoned, who needs
  // no account, or for the patch itself, such as hands to staff an event
  // (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
  // It is born open, since the person entering it is the one who would
  // have reviewed it. The form is HelpRequestForm, shared with the page a
  // member asks on.
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { CaretLeft } from 'phosphor-svelte';
  import HelpRequestForm from '../components/HelpRequestForm.svelte';
  import { helpFromPayload } from '../lib/helpSettings.js';
  import { createdRequests, kindsToEnter, requestBody } from '../lib/helpRequests.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);
  let list = $derived(`/patches/${slug}/lend-a-hand/requests`);

  let help = $state(null);
  let failed = $state(false);
  let saving = $state(false);
  let loadedFor = '';

  $effect(() => {
    if (!slug || slug === loadedFor) return;
    loadedFor = slug;
    help = null;
    load(slug);
  });

  async function load(asked) {
    failed = false;
    try {
      const data = helpFromPayload(await api(`nodes/${asked}/help`));
      if (asked === slug) help = data;
    } catch {
      if (asked === slug) failed = true;
    }
  }

  let kinds = $derived(kindsToEnter(help?.kinds));

  async function save(draft) {
    if (saving) return;
    saving = true;
    try {
      const made = createdRequests(await api(`nodes/${slug}/help/requests`, { method: 'POST', body: requestBody(draft) }));
      showToast('Added', 'success');
      navigate(made.length === 1 ? `/patches/${slug}/help/${made[0].id}` : list);
    } catch (e) {
      showToast(e.message || 'Could not save', 'error');
    } finally {
      saving = false;
    }
  }
</script>

<div class="lt-fade-in page">
  <a href={list} class="lt-btn lt-btn-ghost lt-btn-sm back" onclick={(e) => { e.preventDefault(); navigate(list); }}>
    <CaretLeft size={14} weight="bold" /> Requests
  </a>

  {#if failed}
    <p class="lt-error-text">Could not load this.</p>
    <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(slug)}>Try again</button>
  {:else if !help}
    <p class="lt-muted">Loading...</p>
  {:else if kinds.length === 0}
    <p class="lt-muted">No help types are on.</p>
  {:else}
    <h2 class="title">Add a request</h2>
    <HelpRequestForm mode="enter" {kinds} areas={help.areas} patchName={node?.name || ''} {saving} onsubmit={save} />
  {/if}
</div>

<style>
  .page { max-width: 36rem; }
  .back { margin-bottom: 0.5rem; }
  .title { font-size: 1.2rem; margin: 0 0 0.75rem; }
</style>
