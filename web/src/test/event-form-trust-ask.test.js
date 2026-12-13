/**
 * The trust ask
 * (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar,
 * decision 7, and docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed,
 * decisions 11 and 12).
 *
 * It is one component, TrustAsk, used twice: on the event form, under the
 * notice that an event is about to queue on an unclaimed patch, and on the
 * patch's own page. Answered, never merely seen: waiting, declined-with-
 * cooldown and the open ask are three different sentences, and a waiting ask
 * can be taken back.
 *
 * Source text only — there is no Svelte render library in this project (see
 * event-form-hosting-patch.test.js).
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { eventFormSource } from './event-form-source.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const form = eventFormSource();
const ask = source('components/TrustAsk.svelte');
// Everything from the inline presentation's opening to the end of the markup.
const inline = ask.slice(ask.indexOf('<div class="trust-ask" bind:this={rootEl}>'), ask.indexOf('<style>'));
const page = ask.slice(ask.indexOf('<div class="trust-ask-page"'), ask.indexOf('<div class="trust-ask" bind:this={rootEl}>'));

describe('TrustAsk holds the request', () => {
  it('reads the standing request once, when it mounts', () => {
    expect(ask).toMatch(/take\(await api\('users\/me\/trust-request'\)\)/);
    expect(ask).toMatch(/status = data\.request\?\.status \|\| ''/);
    expect(ask).toMatch(/canAskAgainAt = data\.can_ask_again_at \|\| null/);
    // Not an effect: the parent mounts it only where the ask applies.
    expect(ask).toMatch(/\n  load\(\);\n/);
  });

  it('posts the scope, node ids and optional message on send', () => {
    expect(ask).toMatch(/api\('users\/me\/trust-request', \{ method: 'POST', body \}\)/);
    expect(ask).toMatch(/scope: everywhere \? 'all' : 'patches'/);
    expect(ask).toMatch(/node_ids: everywhere \? \[\] : nodes/);
    expect(ask).toMatch(/message: message\.trim\(\) \|\| undefined/);
  });

  it('preselects its patch and clears scope-to-everywhere when the panel opens', () => {
    expect(ask).toMatch(
      /function openPanel\(\) \{\s*selected = patch \? \[\{ id: patch\.id, slug: patch\.slug, name: patch\.name \}\] : \[\];\s*all = false;/
    );
  });

  it('shows the server’s error text from a 409 or 403', () => {
    expect(ask).toMatch(/error = e\.data\?\.error \|\| e\.message \|\| 'Failed to send that request'/);
    expect(inline).toMatch(/\{#if error\}[\s\S]{0,60}\{error\}/);
    expect(page).toMatch(/\{#if error\}[\s\S]{0,60}\{error\}/);
  });

  it('tells its parent when it has read the request and whether the ask is open', () => {
    expect(ask).toMatch(/ready = \$bindable\(false\)/);
    expect(ask).toMatch(/canAsk = \$bindable\(false\)/);
    expect(ask).toMatch(/canAsk = ready && !waiting && !coolingDown;/);
  });
});

describe('TrustAsk on the event form states every outcome', () => {
  it('keeps the scope picker, so more patches or the whole quilt can be named', () => {
    expect(ask).toContain("import TrustScopePicker from './TrustScopePicker.svelte'");
    expect(inline).toMatch(/<TrustScopePicker[\s\S]{0,80}bind:all[\s\S]{0,40}bind:selected/);
    expect(page).not.toContain('TrustScopePicker');
  });

  it('the ask line, whose last sentence is the button that opens the panel', () => {
    expect(inline).toContain('An instance admin reviews events on unclaimed patches. Add them often?');
    expect(inline).toMatch(/onclick=\{openPanel\}>Ask to be a trusted contributor\.</);
  });

  it('the waiting line, with the way to take it back', () => {
    expect(inline).toContain('Your request to be a trusted contributor is waiting for an admin.');
    expect(inline).toMatch(/\{#if waiting\}/);
    expect(inline).toMatch(/onclick=\{withdraw\}>Withdraw request\.</);
  });

  it('the declined-with-cooldown line, using the project’s date formatter', () => {
    expect(inline).toContain('Your last request was declined. You can ask again on');
    expect(inline).toMatch(/\{formatDay\(canAskAgainAt\)\}/);
    expect(ask).toContain("import { formatDay } from '../lib/datetime.js'");
  });

  it('falls back to the ask line once a decline’s cooldown has passed', () => {
    expect(ask).toMatch(/let coolingDown = \$derived\(status === 'declined' && !canAskAgain\)/);
    // No branch for approved, moot or withdrawn: they fall through the same
    // else as "never asked", which is the open-ask line.
    expect(inline).toMatch(/\{:else if coolingDown\}[\s\S]+?\{:else if panelOpen\}[\s\S]+?\{:else\}/);
  });
});

describe('a waiting request can be withdrawn (decision 12)', () => {
  it('posts to the withdraw route and takes the answer as the new state', () => {
    expect(ask).toMatch(/take\(await api\('users\/me\/trust-request\/withdraw', \{ method: 'POST' \}\)\)/);
  });

  it('is offered on the page’s waiting card beside suggesting an event', () => {
    expect(page).toContain('Your request is waiting');
    expect(page).toContain("An instance admin will answer it. You'll be notified either way.");
    expect(page).toMatch(/>Suggest an event<\/a>[\s\S]{0,260}onclick=\{withdraw\}/);
    expect(page).toContain("'Withdraw request'");
  });

  it('says what a request covers, since withdrawing takes back all of it', () => {
    expect(ask).toMatch(/let coversThis = \$derived\(coversAll \|\| requestNodes\.some\(\(n\) => n\.id === patch\?\.id\)\)/);
    expect(page).toContain('You have a request waiting');
    expect(page).toContain("You can ask about this patch once it's answered.");
    expect(page).toContain('It also covers {nameList(otherNames)}.');
    expect(page).toContain('It asks for every unclaimed patch.');
    expect(page).toMatch(/\{#if coversMore\}\s*<p[^>]*>Withdrawing takes back the whole request\.<\/p>/);
  });
});

describe('TrustAsk on the patch’s own page asks about that patch and no other', () => {
  it('names only its own patch, whatever a picker might hold', () => {
    expect(ask).toMatch(/const everywhere = !page && all;/);
    expect(ask).toMatch(/const nodes = page \? \(patch \? \[patch\.id\] : \[\]\) : selected\.map\(\(n\) => n\.id\);/);
  });

  it('shows the form at once, with Send request and Back', () => {
    expect(page).toMatch(/>Why \(optional\)<\/label>/);
    expect(page).toMatch(/'Send request'/);
    expect(page).toMatch(/href=\{patchHref\}[^>]*>Back<\/a>/);
  });

  it('the declined card names the date', () => {
    expect(page).toContain('Your last request was declined');
    expect(page).toMatch(/You can ask again on \{formatDay\(canAskAgainAt\)\}\./);
  });
});

describe('EventForm wires the trust ask', () => {
  it('renders TrustAsk for the chosen patch and reads its state back', () => {
    expect(form).toContain("import TrustAsk from '../components/TrustAsk.svelte'");
    expect(form).toMatch(
      /<TrustAsk bind:this=\{trustAskRef\} bind:ready=\{trustReady\} bind:canAsk=\{trustCanAsk\} patch=\{trustPatch\} \/>/
    );
    expect(form).toMatch(
      /let trustPatch = \$derived\(\s*hostingPatch \? \{ id: hostingPatch\.id, slug: hostingPatch\.slug, name: hostingPatch\.name \} : null\s*\)/
    );
  });

  it('keeps none of the request logic for itself', () => {
    expect(form).not.toContain("api('users/me/trust-request'");
    expect(form).not.toContain('TrustScopePicker');
  });
});

describe('the ask never appears off the one door it belongs to', () => {
  it('requires an unclaimed patch and willReview, so an active patch shows no ask', () => {
    expect(form).toMatch(
      /let showTrustAsk = \$derived\(\s*!isEdit && !!hostingPatch && hostingPatch\.status === 'unclaimed' && willReview\s*\)/
    );
    expect(form).toMatch(/\{#if showTrustAsk\}\s*<TrustAsk /);
  });

  it('is absent from editing — the ask is about events not yet posted', () => {
    // showTrustAsk itself excludes isEdit, so the pattern above already
    // covers this; this test guards against that clause being dropped.
    expect(form).toMatch(/showTrustAsk = \$derived\(\s*!isEdit &&/);
  });

  it('renders under both places the form already says "will be reviewed", and nowhere else', () => {
    const occurrences = (form.match(/\{@render trustAsk\(\)\}/g) || []).length;
    expect(occurrences).toBe(2);
  });
});

describe('the Repeats control leaves a line where it would be', () => {
  it('shows under the ask’s own condition, and only while the control is absent', () => {
    expect(form).toMatch(/let showRepeatHint = \$derived\(showTrustAsk && trustReady && !showRepeat\)/);
    expect(form).toMatch(/\{#if showRepeat\}[\s\S]+?\{:else if showRepeatHint\}/);
  });

  it('says who can make an event repeat, and offers the ask', () => {
    expect(form).toContain('Only trusted contributors can make an event repeat here.');
    expect(form).toMatch(/onclick=\{\(\) => trustAskRef\?\.open\(\)\}>Ask to be one\.</);
  });

  it('keeps the sentence and drops the button while a request waits or a decline cools down', () => {
    expect(form).toMatch(/\{#if trustCanAsk\}\s*<button[^>]*onclick=\{\(\) => trustAskRef\?\.open\(\)\}/);
  });

  it('opens the one panel above and does not render a second, or wipe a typed message', () => {
    expect(ask).toMatch(/export async function open\(\) \{[\s\S]{0,120}if \(!panelOpen\) openPanel\(\);/);
    expect(ask).toMatch(/rootEl\?\.scrollIntoView/);
    expect(ask).toMatch(/document\.getElementById\(messageId\)\?\.focus\(\{ preventScroll: true \}\)/);
  });
});
