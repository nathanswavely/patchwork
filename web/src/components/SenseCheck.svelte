<script>
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';

  // A sense check asks and decides nothing
  // (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md). Three
  // answers, counts and never names, no tally to win and no vote to cast, so
  // nothing here is the approve and reject of VoteSection and none of its
  // colors are used: none of the three is a yes or a no.
  let {
    proposalId = '',
    // The server's `sense_check` object: open, counts, answered, members,
    // my_answer, can_answer. The page does not work any of it out itself.
    sense = {},
    onChanged = () => {},
  } = $props();

  const ANSWERS = [
    { value: 'good', label: 'Looks good' },
    { value: 'better', label: 'Could be better' },
    { value: 'rethink', label: 'Needs a rethink' },
  ];

  let saving = $state(false);

  let counts = $derived(sense?.counts || { good: 0, better: 0, rethink: 0 });
  let answered = $derived(sense?.answered || 0);
  let members = $derived(sense?.members || 0);
  let mine = $derived(sense?.my_answer || '');
  let mineWords = $derived(ANSWERS.find((a) => a.value === mine)?.label || '');
  // Bars are shares of the people who answered, so the longest is never
  // mistaken for a verdict against a number nobody set.
  let share = (n) => (answered > 0 ? Math.round((n / answered) * 100) : 0);

  async function answer(value) {
    if (saving || value === mine) return;
    saving = true;
    try {
      await api(`proposals/${proposalId}/sense-answer`, { method: 'PUT', body: { answer: value } });
      onChanged();
    } catch (e) {
      showToast(e.message || 'Could not save your answer', 'error');
    } finally {
      saving = false;
    }
  }

  async function takeBack() {
    if (saving) return;
    saving = true;
    try {
      await api(`proposals/${proposalId}/sense-answer`, { method: 'DELETE' });
      onChanged();
    } catch (e) {
      showToast(e.message || 'Could not take your answer back', 'error');
    } finally {
      saving = false;
    }
  }
</script>

<div class="sense-check">
  {#if sense?.can_answer}
    <div class="answer-buttons">
      {#each ANSWERS as a}
        <button
          class="answer-btn"
          class:active={mine === a.value}
          aria-pressed={mine === a.value}
          onclick={() => answer(a.value)}
          disabled={saving}
        >
          {a.label}
        </button>
      {/each}
    </div>
    {#if mine}
      <p class="take-back">
        <button class="lt-btn-link" onclick={takeBack} disabled={saving}>Take back my answer</button>
      </p>
    {/if}
  {/if}

  {#if !sense?.open && mineWords}
    <p class="you-answered lt-muted">You answered: {mineWords}.</p>
  {/if}

  <ul class="answer-rows">
    {#each ANSWERS as a}
      <li class="answer-row">
        <span class="answer-label">{a.label}</span>
        <span class="answer-bar" aria-hidden="true"><span class="answer-fill" style="width: {share(counts[a.value] || 0)}%"></span></span>
        <span class="answer-count">{counts[a.value] || 0}</span>
      </li>
    {/each}
  </ul>

  <p class="answered">{answered} of {members} members answered</p>
  <p class="decides-nothing lt-muted">Nothing is decided by a sense check.</p>
</div>

<style>
  .sense-check {
    padding: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
  }

  .answer-buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
  }

  .answer-btn {
    flex: 1;
    min-width: 8rem;
    padding: 0.6rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    font-size: 0.88rem;
    font-weight: 500;
    cursor: pointer;
    transition: all 150ms ease;
    text-align: center;
  }

  .answer-btn:hover:not(:disabled):not(.active) {
    border-color: var(--color-primary);
  }

  .answer-btn.active {
    background: var(--color-primary);
    border-color: var(--color-primary);
    color: var(--color-btn-on-primary);
  }

  .take-back {
    margin: 0 0 0.75rem;
    font-size: 0.85rem;
  }

  .answer-rows {
    list-style: none;
    margin: 0 0 0.75rem;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .answer-row {
    display: grid;
    grid-template-columns: 9rem 1fr 2rem;
    align-items: center;
    gap: 0.6rem;
    font-size: 0.88rem;
  }

  .answer-bar {
    height: 8px;
    background: var(--color-overlay);
    border-radius: 4px;
    overflow: hidden;
  }

  .answer-fill {
    display: block;
    height: 100%;
    background: var(--color-primary);
    border-radius: 4px;
    transition: width 300ms ease;
  }

  .answer-count {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }

  .you-answered {
    margin: 0 0 0.75rem;
    font-size: 0.85rem;
  }

  .answered {
    margin: 0 0 0.25rem;
    font-size: 0.85rem;
  }

  .decides-nothing {
    margin: 0;
    font-size: 0.82rem;
  }

  @media (max-width: 480px) {
    .answer-row {
      grid-template-columns: 7rem 1fr 2rem;
    }
  }
</style>
