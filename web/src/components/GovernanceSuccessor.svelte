<script>
  import { api } from '../lib/api.js';
  import { allMembers } from '../lib/patchMembers.js';
  import { getUser } from '../stores/auth.svelte.js';
  import { withStepUp, stepUpStatus, PasskeyRequiredError } from '../lib/stepUp.js';
  import PasskeyNotice from './PasskeyNotice.svelte';

  let { slug, successor, isAdmin, markDecided, onReload } = $props();

  let currentSuccessorId = $derived(successor?.user_id || '');
  let successorChoice = $state('');
  let savingSuccessor = $state(false);
  let successorError = $state('');
  let patchMembers = $state([]);

  $effect(() => {
    successorChoice = currentSuccessorId;
  });

  // A successor has to already be in the patch, and cannot be the person
  // naming them — the same two conditions the server enforces.
  let eligibleSuccessors = $derived(
    patchMembers.filter((m) => (m.role === 'member' || m.role === 'admin') && m.user_id !== getUser()?.id)
  );

  // Read the passkey state on load so a missing one shows up *before*
  // someone picks a name and hits a wall they could not see.
  let hasPasskey = $state(true);

  $effect(() => {
    if (isAdmin && slug) {
      loadPatchMembers();
      stepUpStatus().then((s) => { hasPasskey = s.has_passkey !== false; });
    }
  });

  async function loadPatchMembers() {
    try {
      // Every member, since a successor can be any of them.
      patchMembers = await allMembers(slug);
    } catch {
      patchMembers = [];
    }
  }

  async function saveSuccessor() {
    savingSuccessor = true;
    successorError = '';
    try {
      if (successorChoice) {
        // Naming a successor decides who inherits the patch, so the server
        // asks for a fresh passkey the way promotion does (docs/adr/017).
        // Clearing is the safe direction and goes through untouched.
        await withStepUp(() => api(`nodes/${slug}/successor`, { method: 'PUT', body: { user_id: successorChoice } }));
      } else {
        await api(`nodes/${slug}/successor`, { method: 'DELETE' });
      }
      markDecided();
      await onReload();
    } catch (e) {
      successorError = e instanceof PasskeyRequiredError
        ? 'Naming a successor needs a passkey. Enroll one in Security settings first.'
        : e.message || 'Failed to save';
    } finally {
      savingSuccessor = false;
    }
  }
</script>

<div class="successor">
  {#if successor?.user_id}
    <p class="successor-line">
      Successor: <strong>{successor.display_name || successor.username}</strong>. If the current admin steps away, the patch passes to them.
    </p>
  {:else}
    <p class="successor-line lt-muted">No successor named.</p>
  {/if}

  {#if isAdmin}
    <div class="successor-controls">
      <select class="lt-field" bind:value={successorChoice} disabled={savingSuccessor}>
        <option value="">Nobody</option>
        {#each eligibleSuccessors as m}
          <option value={m.user_id}>{m.display_name || m.username}</option>
        {/each}
      </select>
      <button class="lt-btn lt-btn-sm" onclick={saveSuccessor} disabled={savingSuccessor || successorChoice === (successor?.user_id || '')}>
        {savingSuccessor ? 'Saving...' : 'Save'}
      </button>
    </div>
    <PasskeyNotice show={!hasPasskey} action="name a successor" />
    {#if successorError}
      <p class="successor-error">{successorError}</p>
    {/if}
    <p class="successor-hint lt-muted">
      Naming a successor is also what lets you leave a patch you run alone.
    </p>
  {/if}
</div>

<style>
  .successor {
    margin-top: 0.85rem;
    padding-top: 0.85rem;
    border-top: 1px solid var(--color-border);
  }

  .successor-line {
    font-size: 0.85rem;
    margin: 0;
  }

  .successor-controls {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }

  .successor-controls select {
    flex: 1 1 12rem;
    min-width: 0;
  }

  .successor-error {
    font-size: 0.8rem;
    color: var(--color-error);
    margin: 0.4rem 0 0;
  }

  .successor-hint {
    font-size: 0.78rem;
    margin: 0.4rem 0 0;
  }
</style>
