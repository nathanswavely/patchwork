/**
 * Mentions (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
 *
 * The server sends a body with "@username" in it and, beside it, a
 * `mentions` array naming who is really linked. A handle that is not in the
 * array is just text somebody typed: a person outside the room, a deleted
 * account, "@everyone". So nothing here decides who is mentioned; it only
 * finds the places the server already said are mentions.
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

/**
 * Turn the mentions inside rendered, sanitized HTML into profile links.
 * Works on text nodes only and builds each link through the DOM, so a
 * display name is always text and never markup. Text inside a link or a
 * code block is left alone.
 */
export function linkMentionsInHtml(html, mentions) {
  if (!html || !mentions || mentions.length === 0 || typeof document === 'undefined') return html;
  const tpl = document.createElement('template');
  tpl.innerHTML = html;
  const walker = document.createTreeWalker(tpl.content, NodeFilter.SHOW_TEXT);
  const targets = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (!node.nodeValue.includes('@')) continue;
    if (node.parentElement && node.parentElement.closest('a, code, pre')) continue;
    targets.push(node);
  }
  for (const node of targets) {
    const parts = splitMentions(node.nodeValue, mentions);
    if (parts.length === 1 && parts[0].text !== undefined) continue;
    const frag = document.createDocumentFragment();
    for (const part of parts) {
      if (part.mention) {
        const a = document.createElement('a');
        a.className = 'mention';
        a.href = '/users/' + encodeURIComponent(part.mention.username);
        a.textContent = mentionLabel(part.mention);
        frag.appendChild(a);
      } else {
        frag.appendChild(document.createTextNode(part.text));
      }
    }
    node.parentNode.replaceChild(frag, node);
  }
  return tpl.innerHTML;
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
