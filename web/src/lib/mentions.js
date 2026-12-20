/**
 * Mentions (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
 *
 * The server sends a body with "@username" in it and, beside it, a
 * `mentions` array naming who is really linked. A handle that is not in the
 * array is just text somebody typed: a person outside the room, "@everyone".
 * A mention the reader is given no person for ("@Hidden member",
 * "@Deleted account") arrives as those words, with its place in an
 * `unnamed_mentions` array. So nothing here decides who is mentioned; it
 * only finds the places the server already said are mentions.
 */

// A username (internal/auth/username.go) after an "@". Kept in step with
// mentionHandleRe in internal/handler/mentions.go, which is the rule.
const HANDLE = /@([a-z0-9][a-z0-9-]{1,28}[a-z0-9])/g;
const NEIGHBOUR = /[A-Za-z0-9_]/;

/**
 * Split text into plain strings and mentions. Returns an array of
 * `{ text }` and `{ mention }` parts, in order. `mentions` is the array the
 * API sent with the body.
 */
export function splitMentions(text, mentions) {
  const byName = new Map((mentions || []).map((m) => [m.username, m]));
  if (!text || byName.size === 0) return [{ text: text || '' }];
  const parts = [];
  let last = 0;
  for (const m of text.matchAll(HANDLE)) {
    const start = m.index;
    const end = start + m[0].length;
    const before = start > 0 ? text[start - 1] : '';
    const after = end < text.length ? text[end] : '';
    if (before && (NEIGHBOUR.test(before) || before === '@' || before === '/')) continue;
    if (after && NEIGHBOUR.test(after)) continue;
    const who = byName.get(m[1]);
    if (!who) continue;
    if (start > last) parts.push({ text: text.slice(last, start) });
    parts.push({ mention: who });
    last = end;
  }
  if (last < text.length) parts.push({ text: text.slice(last) });
  return parts;
}

/** What a linked mention reads as: the person's name, as the API gave it. */
export function mentionLabel(who) {
  return '@' + (who.display_name || who.username);
}

// Two private-use characters stand around the number of an unnamed mention
// while the text goes through Markdown. No keyboard types them, and any that
// arrive in a body are taken out before ours go in.
const OPEN = '';
const CLOSE = '';
const MARK = /(\d+)/g;
const STRAY = /[]/g;

/**
 * Put a marker where the server said a mention names nobody.
 *
 * `spans` is the `unnamed_mentions` array sent beside a body: `{ start, end }`
 * in code points, around a "@Hidden member", "@Deleted account" or
 * "@Someone" the server wrote in place of a person. The page cannot find
 * those by their words, because anyone may type the same words by hand, so
 * it goes by the places and nothing else. Returns `{ text, labels }`: the
 * text to hand to Markdown, and what each marker stood for.
 */
export function markUnnamed(text, spans) {
  if (!text || !spans || spans.length === 0) return { text: text || '', labels: [] };
  const points = Array.from(text);
  const ordered = spans
    .filter((s) => Number.isInteger(s.start) && Number.isInteger(s.end))
    .filter((s) => s.start >= 0 && s.start < s.end && s.end <= points.length)
    .sort((a, b) => a.start - b.start);
  const plain = (from, to) => points.slice(from, to).join('').replace(STRAY, '');
  const labels = [];
  let out = '';
  let last = 0;
  for (const span of ordered) {
    if (span.start < last) continue;
    out += plain(last, span.start) + OPEN + labels.length + CLOSE;
    labels.push(points.slice(span.start, span.end).join(''));
    last = span.end;
  }
  out += plain(last, points.length);
  return { text: out, labels };
}

function escapeHtml(s) {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

/**
 * Turn the mentions inside rendered, sanitized HTML into chips.
 *
 * A person the server listed becomes a link to their profile. A marker from
 * `markUnnamed` becomes the same chip, muted, with no link and nothing to
 * follow: the reader sees that somebody was mentioned and not who.
 * Works on text nodes only and builds each chip through the DOM, so a
 * display name or a label is always text and never markup. Text inside a
 * link or a code block is left alone, and a marker there goes back to being
 * its words.
 */
export function linkMentionsInHtml(html, mentions, labels = []) {
  if (!html) return html;
  const label = (_, i) => labels[Number(i)] ?? '';
  const named = mentions && mentions.length > 0;
  if (typeof document === 'undefined') return html.replace(MARK, (m, i) => escapeHtml(label(m, i)));
  if (!named && labels.length === 0) return html;
  const tpl = document.createElement('template');
  tpl.innerHTML = html;
  const walker = document.createTreeWalker(tpl.content, NodeFilter.SHOW_TEXT);
  const targets = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const value = node.nodeValue;
    if (!value.includes('@') && !value.includes(OPEN)) continue;
    if (node.parentElement && node.parentElement.closest('a, code, pre')) {
      if (value.includes(OPEN)) node.nodeValue = value.replace(MARK, label);
      continue;
    }
    targets.push(node);
  }
  for (const node of targets) {
    const frag = document.createDocumentFragment();
    let changed = false;
    const addNamed = (text) => {
      if (!text) return;
      for (const part of named ? splitMentions(text, mentions) : [{ text }]) {
        if (part.mention) {
          const a = document.createElement('a');
          a.className = 'mention';
          a.href = '/users/' + encodeURIComponent(part.mention.username);
          a.textContent = mentionLabel(part.mention);
          frag.appendChild(a);
          changed = true;
        } else {
          frag.appendChild(document.createTextNode(part.text));
        }
      }
    };
    const value = node.nodeValue;
    let last = 0;
    for (const m of value.matchAll(MARK)) {
      addNamed(value.slice(last, m.index));
      const chip = document.createElement('span');
      chip.className = 'mention mention-unnamed';
      chip.textContent = label(m[0], m[1]);
      frag.appendChild(chip);
      changed = true;
      last = m.index + m[0].length;
    }
    addNamed(value.slice(last));
    if (changed) node.parentNode.replaceChild(frag, node);
  }
  // A marker that landed in an attribute (a link's title) is its words too.
  return tpl.innerHTML.replace(MARK, (m, i) => escapeHtml(label(m, i)));
}

/**
 * The handle being typed at the caret, if there is one: the text after the
 * last "@" when nothing but handle characters follows it. Returns
 * `{ start, query }` (start is the index of the "@") or null.
 */
export function mentionAtCaret(value, caret) {
  const before = value.slice(0, caret);
  const m = /(^|[^A-Za-z0-9_@/])@([a-z0-9-]{0,30})$/i.exec(before);
  if (!m) return null;
  return { start: before.length - m[2].length - 1, query: m[2].toLowerCase() };
}
