<script>
  /**
   * A textarea that offers names after an "@" (docs/adr/
   * 2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
   *
   * The names come from the patch's members list and from nowhere else
   * (decision 5), so this offers exactly the people the writer could
   * already list: everyone in the room for a member, the published list for
   * a follower. Picking one writes "@username" into the text. Whether that
   * becomes a mention is the server's decision when the text is saved; a
   * name typed by hand works the same way, and one that names nobody in the
   * room simply stays text.
   */
  import { api } from '../lib/api.js';
  import { mentionAtCaret } from '../lib/mentions.js';

  let {
    value = $bindable(''),
    slug = '',
    rows = 3,
    placeholder = '',
    disabled = false,
    id = undefined,
  } = $props();

  let el = $state(null);
  let people = $state([]);
  let active = $state(0);
  let at = $state(null); // { start, query } while a handle is being typed
  let timer = null;
  let asked = 0;

  function close() {
    people = [];
    at = null;
    if (timer) clearTimeout(timer);
  }

  function look() {
    if (!slug || !el) return close();
    const found = mentionAtCaret(value, el.selectionStart ?? value.length);
    if (!found || found.query.length < 1) return close();
    at = found;
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => ask(found.query), 150);
  }

  async function ask(query) {
    const mine = ++asked;
    try {
      // The members list, searched on the server under its own gate.
      const data = await api(`nodes/${slug}/members?search=${encodeURIComponent(query)}&limit=6`);
      if (mine !== asked || !at) return;
      people = (data.items || []).filter((p) => p.username);
      active = 0;
    } catch (e) {
      if (mine === asked) people = [];
    }
  }

  function pick(person) {
    if (!at || !el) return;
    const caret = el.selectionStart ?? value.length;
    const insert = '@' + person.username + ' ';
    value = value.slice(0, at.start) + insert + value.slice(caret);
    const next = at.start + insert.length;
    close();
    // After Svelte writes the new value back into the textarea.
    queueMicrotask(() => {
      el.focus();
      el.setSelectionRange(next, next);
    });
  }

  function onkeydown(e) {
    if (people.length === 0) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      active = (active + 1) % people.length;
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      active = (active - 1 + people.length) % people.length;
    } else if (e.key === 'Enter' || e.key === 'Tab') {
      e.preventDefault();
      pick(people[active]);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      close();
    }
  }
</script>

<div class="mention-field">
  <textarea
    class="lt-field"
    bind:this={el}
    bind:value
    {id}
    {rows}
    {placeholder}
    {disabled}
    oninput={look}
    onclick={look}
    {onkeydown}
    onblur={() => setTimeout(close, 150)}
    aria-autocomplete="list"
    aria-expanded={people.length > 0}
  ></textarea>
  {#if people.length > 0}
    <ul class="lt-popover mention-list" role="listbox" aria-label="People to mention">
      {#each people as person, i (person.user_id)}
        <li role="option" aria-selected={i === active}>
          <button
            type="button"
            class="mention-option"
            class:active={i === active}
            onmousedown={(e) => { e.preventDefault(); pick(person); }}
          >
            <span class="mention-name">{person.display_name || person.username}</span>
            <span class="lt-muted">@{person.username}</span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .mention-field {
    position: relative;
    width: 100%;
  }

  .mention-field textarea {
    width: 100%;
  }

  .mention-list {
    position: absolute;
    left: 0;
    top: 100%;
    z-index: 30;
    margin: 0.2rem 0 0;
    padding: 0.25rem;
    list-style: none;
    min-width: 14rem;
    max-width: 100%;
    display: block;
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 6px 20px rgb(0 0 0 / 0.25);
  }

  .mention-option {
    display: flex;
    gap: 0.5rem;
    align-items: baseline;
    width: 100%;
    padding: 0.4rem 0.5rem;
    text-align: left;
    font-size: 0.88rem;
    background: none;
    border: none;
    border-radius: var(--radius);
    color: var(--color-text);
    cursor: pointer;
    min-height: var(--lt-target);
  }

  .mention-option.active,
  .mention-option:hover {
    background: var(--color-overlay);
  }

  .mention-name {
    font-weight: 600;
  }
</style>
