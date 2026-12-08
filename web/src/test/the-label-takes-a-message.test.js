/**
 * The web half of docs/adr/2026-12-02-the-label-takes-a-message.md: the form
 * on the Label, "Report a problem" in the page footer, and the Messages tab
 * of the instance queue. Source text only.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function shipped(rel) {
  return readFileSync(resolve(__dirname, '..', rel), 'utf8')
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

describe('the four topics', () => {
  const src = shipped('lib/labelMessage.js');
  it('carry the contract values and labels, in order', () => {
    const order = [
      "{ value: 'person_or_post', label: 'A person or something posted' }",
      "{ value: 'account', label: 'My account' }",
      "{ value: 'broken', label: 'Something is broken' }",
      "{ value: 'other', label: 'Something else' }",
    ].map((t) => src.indexOf(t));
    expect(order.every((i) => i > -1)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
  });
});

describe('the form on the Label', () => {
  const src = shipped('pages/Label.svelte');
  it('posts to the public route', () => {
    expect(src).toContain("api('label/message', { method: 'POST', body: payload })");
  });
  it('says what it is and what it cannot do', () => {
    expect(src).toContain('Write to the people who run this quilt');
    expect(src).toContain("It goes to this quilt's admins. They can't reply here, so leave an address if you want an answer.");
    expect(src).toContain("It goes to this quilt's admins. They can't reply inside Patchwork.");
    expect(src).toContain('<option value="" disabled>Choose one</option>');
  });
  it('sits under the stewards and inside the published branch', () => {
    expect(src.indexOf('id="write"')).toBeGreaterThan(src.indexOf('class="stewards"'));
    expect(src.indexOf('id="write"')).toBeGreaterThan(src.indexOf('{:else}\n    <header'));
  });
  it('caps the message and asks for an address only of a signed-out reader', () => {
    expect(src).toContain('maxlength="4000"');
    expect(src).toContain('{#if left < 200}');
    expect(src).toMatch(/\{#if !signedIn\}\s*<label class="write-field">\s*<span>An address to answer you at \(optional\)<\/span>\s*<input class="lt-field" type="email" autocomplete="email"/);
  });
  it('hides the honeypot off-screen, not with display:none or type=hidden', () => {
    const trap = src.match(/<div class="write-trap"[\s\S]*?<\/div>/)[0];
    expect(trap).toContain('aria-hidden="true"');
    expect(trap).toContain('name="website"');
    expect(trap).toContain('tabindex="-1"');
    expect(trap).toContain('autocomplete="off"');
    expect(trap).not.toContain('type="hidden"');
    const css = src.match(/\.write-trap \{[^}]*\}/)[0];
    expect(css).toContain('left: -10000px');
    expect(css).not.toContain('display');
  });
  it('lists what a bug report carries, and only for a bug', () => {
    expect(src).toMatch(/\{#if topic === 'broken'\}\s*<div class="write-attached">\s*<h3>Sent with your message<\/h3>/);
    for (const s of ['The page you were on', "This quilt's version", 'Your browser', '{label.version}', '{userAgent}', 'navigator.userAgent']) {
      expect(src).toContain(s);
    }
    expect(src).toMatch(/if \(topic === 'broken'\) \{\s*payload\.page = pageValue;\s*payload\.client = userAgent;/);
  });
  it('guards the deep link', () => {
    expect(src).toContain('isSafeRedirectPath(from) ? from.slice(0, 300) : \'/label\'');
    expect(src).toContain("getQuery()");
    expect(src).toContain("q.get('write')");
    expect(readFileSync(resolve(__dirname, '../stores/router.svelte.js'), 'utf8')).toContain("!path.startsWith('//')");
  });
  it('answers in the words it was given', () => {
    expect(src).toContain('Sent. The people who run this quilt will see it.');
    expect(src).toContain('Write another');
    expect(src).toContain('Too many messages from here just now. Try again in a while.');
    expect(src).toContain("That didn't send. Try again.");
    expect(src).toContain('disabled={!canSend}');
  });
});

describe('the page footer', () => {
  const src = shipped('components/LabelFooter.svelte');
  it('has Report a problem once, in the page variant, only when published', () => {
    expect(src.match(/Report a problem/g)).toHaveLength(1);
    const page = src.slice(src.indexOf('{:else}\n  <footer'));
    const overlay = src.slice(0, src.indexOf('{:else}\n  <footer'));
    expect(page).toMatch(/\{#if label\?\.published\}\s*<span class="strip-sep">&middot;<\/span>\s*<a href=\{`\/label\?write=broken&from=\$\{encodeURIComponent\(getPath\(\)\)\}`\}/);
    expect(overlay).not.toContain('Report a problem');
  });
});

describe('the Messages tab', () => {
  const page = shipped('pages/AdminReports.svelte');
  const q = shipped('components/LabelMessagesQueue.svelte');
  it('opens from ?tab=messages and writes the tab back to the URL', () => {
    expect(page).toContain("getQuery().get('tab') === 'messages'");
    expect(page).toContain('replaceRoute(');
    expect(page).toContain('>Reports</button>');
    expect(page).toContain('>Messages</button>');
  });
  it('reads the admin route with a status and a topic filter', () => {
    expect(q).toContain('admin/label/messages?');
    for (const s of ['Waiting', 'Handled', 'Dismissed', 'All', 'Any topic']) expect(q).toContain(s);
  });
  it('never renders message text as markup', () => {
    expect(q).not.toContain('{@html');
    expect(q).toContain('{m.body}');
    expect(q).toContain('white-space: pre-wrap');
  });
  it('says who sent it, or that nobody can be answered', () => {
    expect(q).toContain('`/users/${m.sender.username}`');
    expect(q).toContain('mailto:${m.reply_to}');
    expect(q).toContain('No account and no address. There is nobody to answer.');
  });
  it('sends the two actions and shows who answered', () => {
    expect(q).toContain("answer(m, 'handled')");
    expect(q).toContain("answer(m, 'dismiss')");
    expect(q).toContain("method: 'PATCH', body });");
    expect(q).toContain('Handled by @{m.handled_by_username}');
    expect(q).toContain('Dismissed by @{m.handled_by_username}');
    expect(q).toContain('No messages waiting.');
  });
  it('tells the admin shell so the Review badge re-counts', () => {
    expect(q).toContain("import { adminInboxChanged } from '../stores/adminInbox.svelte.js';");
    expect(q).toMatch(/showToast\(action === 'handled'[^\n]*\n[^\n]*\n\s*adminInboxChanged\(\);/);
  });
});

describe('the Messages queue after review', () => {
  const queue = () => shipped('components/LabelMessagesQueue.svelte');

  // The form is open to anyone, so the queue pages like the reports beside it.
  it('reads next_cursor and asks for the next page with after', () => {
    const src = queue();
    expect(src).toContain("nextCursor = data.next_cursor || '';");
    expect(src).toContain("if (append && nextCursor) params.set('after', nextCursor);");
    expect(src).toContain('onclick={() => load(true)}>Load more</button>');
    expect(src).toContain('retry={() => load()}');
  });

  it('links a reply-to address only when a mailto: link would read it as an address', () => {
    expect(queue()).toContain('{#if mailtoSafe(m.reply_to)}<a href={`mailto:${m.reply_to}`}>{m.reply_to}</a>{:else}{m.reply_to}{/if}');
  });

  it('names nobody where the admin who answered has since deleted their account', () => {
    const src = queue();
    expect(src).toContain('{#if m.handled_by_username}Handled by @{m.handled_by_username}{:else}Handled{/if}');
    expect(src).toContain('{#if m.handled_by_username}Dismissed by @{m.handled_by_username}{:else}Dismissed{/if}');
  });
});

describe('mailtoSafe matches the server rule', async () => {
  const { mailtoSafe } = await import('../lib/labelMessage.js');
  it('accepts an ordinary address and refuses mailto parameters and extra recipients', () => {
    expect(mailtoSafe('a.b+tag@example.co.uk')).toBe(true);
    for (const bad of ['a@b.org?bcc=x%40evil.org', 'a@b.org&body=hi', 'a,b@c.org', 'a@b.org;c@d.org', 'a@b@c', 'x y@z.org', '', null]) {
      expect(mailtoSafe(bad)).toBe(false);
    }
  });
});

// docs/adr/2026-12-08-a-message-gets-one-answer.md
describe('a message gets one answer', () => {
  const q = shipped('components/LabelMessagesQueue.svelte');
  it('offers a reply only to a signed-in sender, on a waiting message', () => {
    const pending = q.slice(q.indexOf("{#if m.status === 'pending'}"), q.indexOf("{:else if m.status === 'handled'}"));
    expect(pending).toContain('{#if m.sender}');
    expect(pending).toContain('Reply to @{m.sender.username}');
    expect(pending).toContain('maxlength="4000"');
  });
  it('sends the reply with handled and never with dismiss', () => {
    expect(q).toContain("const reply = action === 'handled' ? (replies[m.id] || '').trim() : '';");
    expect(q).toContain('const body = reply ? { action, reply } : { action };');
  });
  it('says plainly that it is not a conversation', () => {
    expect(q).toContain("They can't reply to it; to say more, they write again.");
  });
  it('shows what was sent, as text, on a handled message', () => {
    expect(q).toContain('{#if m.reply}');
    expect(q).toContain('<p class="msg-text">{m.reply}</p>');
  });
});
