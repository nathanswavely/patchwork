/**
 * The web half of docs/adr/2026-12-02-the-label-takes-a-message.md, as
 * amended by docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md: the
 * feedback form at /feedback, the Label's link to it, "Feedback" in both
 * footers, and the Feedback tab of the instance queue. Source text only.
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

describe('the feedback form at /feedback', () => {
  const src = shipped('pages/Feedback.svelte');
  it('posts to the public route', () => {
    expect(src).toContain("api('label/message', { method: 'POST', body: payload })");
  });
  it('says what it is and what it cannot do', () => {
    expect(src).toContain('<title>Feedback | {instanceName}</title>');
    expect(src).toContain('<h1>Send feedback</h1>');
    expect(src).toContain("It goes to this quilt's admins. They can't reply here, so leave an address if you want an answer.");
    expect(src).toContain("It goes to this quilt's admins. They can send you one answer, as a notification.");
    expect(src).not.toContain("They can't reply inside Patchwork.");
    expect(src).toContain('<option value="" disabled>Choose one</option>');
  });
  it('is the quilt\'s own route, and does not wait for a Label', () => {
    const app = readFileSync(resolve(__dirname, '../App.svelte'), 'utf8');
    expect(readFileSync(resolve(__dirname, '../lib/appRoutes.js'), 'utf8')).toContain("addRoute('/feedback', 'feedback');");
    expect(app).toMatch(/routeName === 'feedback'\}\s*<Feedback \/>/);
    expect(app).not.toContain('/label/write');
    expect(src).not.toContain('label?.published');
    expect(src).not.toContain('No Label yet');
  });
  it('offers the public feedback link under the form, by its host, never as a second button', () => {
    expect(src).toContain("let publicHref = $derived(httpHref(label?.feedback_url || ''));");
    expect(src).toMatch(/\{#if publicHref && publicHost\}\s*<p class="write-public lt-muted">\s*Rather say it in public\? This quilt also takes feedback at\s*<a href=\{publicHref\} target="_blank" rel="noopener">\{publicHost\}<\/a>\./);
    expect(src.indexOf('class="write-public')).toBeGreaterThan(src.indexOf('</form>'));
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
    for (const s of ['The page you were on', "This quilt's version", 'Your browser', '{label?.version}', '{userAgent}', 'navigator.userAgent']) {
      expect(src).toContain(s);
    }
    expect(src).toMatch(/if \(topic === 'broken'\) \{\s*payload\.page = pageValue;\s*payload\.client = userAgent;/);
  });
  it('guards the deep link', () => {
    expect(src).toContain('if (isSafeRedirectPath(from)) pageValue = from.slice(0, 300);');
    expect(src).toContain("getQuery()");
    expect(src).toContain("q.get('topic')");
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

describe('the Label links to the form and no longer carries it', () => {
  const src = shipped('pages/Label.svelte');
  it('has no form of its own', () => {
    expect(src).not.toContain('<form');
    expect(src).not.toContain("api('label/message'");
    expect(src).not.toContain('id="write"');
  });
  it('links to /feedback from the links row, below what the quilt runs on', () => {
    expect(src).toMatch(/<a class="lt-btn lt-btn-secondary" href="\/feedback" onclick=\{goFeedback\}>\s*<ChatCircleText size=\{16\} weight="duotone" \/> Send feedback\s*<\/a>/);
    const link = src.indexOf('href="/feedback"');
    expect(link).toBeGreaterThan(src.indexOf('class="stewards"'));
    expect(link).toBeGreaterThan(src.indexOf('<section class="costs">'));
    expect(link).toBeLessThan(src.indexOf('<section class="the-door">'));
  });
  it('the links row renders without a support link, and the public feedback link is not on it', () => {
    expect(src).not.toContain('{#if label.support_url || label.feedback_url}');
    expect(src).not.toContain('label.feedback_url');
    expect(src.match(/Send feedback/g)).toHaveLength(1);
  });
  it('sends an old /label?write= link on to Feedback with what it carried', () => {
    expect(src).toContain("const write = q.get('write');");
    expect(src).toContain('new URLSearchParams({ topic: write })');
    expect(src).toContain("replaceRoute(`/feedback?${next}`);");
  });
});

describe('the page footer', () => {
  const src = shipped('components/LabelFooter.svelte');
  it('has Feedback in both variants, whether or not a Label is published', () => {
    expect(src).not.toContain('Report a problem');
    expect(src).toContain('let feedbackHref = $derived(`/feedback?from=${encodeURIComponent(getPath())}`);');
    const page = src.slice(src.indexOf('{:else}\n  <footer'));
    const overlay = src.slice(src.indexOf('<div class="label-strip">'), src.indexOf('{:else}\n  <footer'));
    for (const part of [page, overlay]) {
      expect(part).toMatch(/<a href="\/terms"[^\n]*>Terms<\/a>\s*<span class="strip-sep">&middot;<\/span>\s*<a href=\{feedbackHref\} onclick=\{goFeedback\}>Feedback<\/a>/);
    }
  });
});

describe('the Messages tab', () => {
  const page = shipped('pages/AdminReports.svelte');
  const q = shipped('components/LabelMessagesQueue.svelte');
  it('opens from ?tab=messages and writes the tab back to the URL', () => {
    expect(page).toContain("getQuery().get('tab') === 'messages'");
    expect(page).toContain('replaceRoute(');
    expect(page).toContain('>Reports</button>');
    expect(page).toContain('>Feedback</button>');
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
    expect(q).toContain("They can't reply to it.");
  });
  it('shows what was sent, as text, on a handled message', () => {
    expect(q).toContain('{#if m.reply}');
    expect(q).toContain('<p class="msg-text">{m.reply}</p>');
  });
});
