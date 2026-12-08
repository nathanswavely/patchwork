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
  import { caretPlace } from '../lib/caret.js';

  let {
    value = $bindable(''),
    slug = '',
    rows = 3,
    placeholder = '',
    disabled = false,
    id = undefined,
  } = $props();

  let el = $state(null);
  let listEl = $state(null);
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

  /**
   * Put the list just under the line the "@" is on, starting at the "@".
   *
   * It used to hang under the whole textarea, so on the first line of a tall
   * composer the names opened a long way below the words being typed. The
   * styles are written straight onto the element: this runs on every
   * keystroke, scroll and resize, and none of it is state anything reads.
   */
  function place() {
    if (!el || !listEl || !at) return;
    const gap = 4;
    const caret = caretPlace(el, at.start);
    const line = el.offsetTop + caret.top - el.scrollTop;
    // A line scrolled out of the textarea keeps the list at the nearer edge
    // of the box, not out over whatever is above or below it.
    const lineTop = Math.min(Math.max(line, el.offsetTop), el.offsetTop + el.offsetHeight - caret.height);
    const field = el.offsetParent ? el.offsetParent.getBoundingClientRect() : { top: 0, left: 0 };
    const viewH = document.documentElement.clientHeight;
    const viewW = document.documentElement.clientWidth;
    const h = listEl.offsetHeight;
    const w = listEl.offsetWidth;

    let top = lineTop + caret.height + gap;
    // No room under the line and room over it: open upward.
    if (field.top + top + h > viewH - gap && field.top + lineTop - gap - h >= gap) {
      top = lineTop - gap - h;
    }
    let left = el.offsetLeft + caret.left - el.scrollLeft;
    left = Math.min(left, el.offsetLeft + el.offsetWidth - w, viewW - gap - w - field.left);
    left = Math.max(left, el.offsetLeft, gap - field.left);

    listEl.style.top = `${Math.round(top)}px`;
    listEl.style.left = `${Math.round(left)}px`;
  }

  // The list has a size only once it is on the page, and a new set of names
  // is a new height.
  $effect(() => {
    if (listEl && people.length > 0 && at) place();
  });

  // The textarea can be dragged to a new size, which moves every wrap.
  $effect(() => {
    if (!el || typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(place);
    watch.observe(el);
    return () => watch.disconnect();
  });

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

<svelte:window onresize={place} onscroll={place} />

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
    onscroll={place}
    {onkeydown}
    onblur={() => setTimeout(close, 150)}
    aria-autocomplete="list"
    aria-expanded={people.length > 0}
  ></textarea>
  {#if people.length > 0}
    <ul class="lt-popover mention-list" role="listbox" aria-label="People to mention" bind:this={listEl}>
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
    /* place() moves it to the line being typed; this is where it sits for
       the instant before that. */
    left: 0;
    top: 100%;
    z-index: 30;
    margin: 0;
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
