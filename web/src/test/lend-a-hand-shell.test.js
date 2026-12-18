/**
 * "Lend a hand" (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
 * decision 4): the door on a patch's page, the page with its two sections,
 * and the coordinators' paged list.
 *
 * There is no Svelte render library in this project, so the wiring is
 * asserted against the source text. The rules (the whole ask, its limits,
 * the statuses in words) are pure functions tested in helpVolunteer.test.js.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

// Comments blanked, so a rule is held to what ships and not to its notes.
function shipped(relPath) {
  return source(relPath)
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

const FILES = [
  'pages/PatchHelpDesk.svelte',
  'lib/helpSections.js',
  'components/HelpVolunteer.svelte',
  'components/HelpVolunteerCard.svelte',
  'components/HelpVolunteers.svelte',
  'components/LendAHandDoor.svelte',
  'lib/helpVolunteer.js',
];

function apiCalls() {
  const calls = [];
  for (const file of FILES) {
    const src = shipped(file);
    const re = /api\(`([^`]+)`(?:,\s*\{\s*method:\s*'([A-Z]+)')?/g;
    let m;
    while ((m = re.exec(src))) {
      calls.push(`${m[2] || 'GET'} ${m[1].replace(/\?.*$/, '')}`);
    }
    // No call hides behind a string built somewhere else.
    expect(src.match(/\bapi\(/g)?.length || 0, file).toBe((src.match(/\bapi\(`/g) || []).length);
  }
  return calls;
}

describe('the door', () => {
  const head = shipped('components/PatchProfileHead.svelte');
  const door = shipped('components/LendAHandDoor.svelte');

  it('is drawn from takes_volunteers on the node payload', () => {
    expect(head).toContain('takesVolunteers: data.takes_volunteers === true,');
    expect(head).toMatch(/let lendAHand = \$derived\(\s*loaded\?\.takesVolunteers === true/);
    expect(head).toContain('{#if lendAHand}<LendAHandDoor {slug} />{/if}');
  });

  it('sits beside the relationship row, and not for the room, a banned viewer or a moved patch', () => {
    expect(head.indexOf('<LendAHandDoor')).toBeGreaterThan(head.indexOf('<PatchRelationship'));
    expect(head).toContain("membershipRole !== 'member' && membershipRole !== 'admin'");
    expect(head).toContain('!isBanned && !node?.moved_to');
  });

  it('leads to the page, and sends a signed-out person to sign in and back', () => {
    expect(door).toContain('let href = $derived(`/patches/${slug}/lend-a-hand`);');
    expect(door).toContain('navigate(isLoggedIn() ? href : `/login?redirect=${encodeURIComponent(href)}`);');
    expect(door).toContain('Lend a hand');
  });
});

describe('the route and the page', () => {
  const routes = source('lib/appRoutes.js');
  const app = source('App.svelte');
  const page = shipped('pages/PatchHelpDesk.svelte');

  it('is registered, a section path before the bare one', () => {
    const section = routes.indexOf("addRoute('/patches/:slug/lend-a-hand/:section', 'patchHelpDeskSection')");
    const bare = routes.indexOf("addRoute('/patches/:slug/lend-a-hand', 'patchHelpDesk')");
    expect(section).toBeGreaterThan(-1);
    expect(bare).toBeGreaterThan(section);
  });

  it('renders inside the patch shell, signed in, on its own tab', () => {
    expect(app).toContain("import PatchHelpDesk from './pages/PatchHelpDesk.svelte'");
    expect(app.match(/'patchHelpDesk', 'patchHelpDeskSection'/g)).toHaveLength(2); // shell routes and auth-guarded
    expect(app).toContain("if (name.startsWith('patchHelpDesk')) return 'lend-a-hand';");
    expect(app).toContain('<PatchHelpDesk />');
  });

  it('leaves its name to the tab and renders the registry', () => {
    expect(page).not.toContain('<h1>');
    expect(page).toContain("import { helpSections } from '../lib/helpSections.js'");
    expect(page).toContain('<Section {slug} {node} {volunteering} {onVolunteering} />');
  });

  it('has the two sections, the one for coordinators first', () => {
    const sections = shipped('lib/helpSections.js');
    expect(sections).toContain("{ id: 'volunteer', label: 'Sign up', component: HelpVolunteer, forCoordinators: false }");
    expect(sections).toContain("{ id: 'volunteers', label: 'Volunteers', component: HelpVolunteers, forCoordinators: true }");
  });

  it('learns who coordinates from viewer.coordinates, never from the admins\' setup read', () => {
    expect(page).toContain('api(`nodes/${asked}/help/volunteering`)');
    expect(page).toContain('let coordinates = $derived(volunteering?.viewer.coordinates === true);');
    expect(page).toContain('(!s.forCoordinators || coordinates) && (!s.forMembers || volunteering.viewer.member)');
    for (const file of FILES) {
      expect(shipped(file), file).not.toMatch(/nodes\/\$\{\w+\}\/help`/);
    }
  });

  it('forgets the last patch when the slug changes', () => {
    expect(page).toMatch(/if \(!slug \|\| slug === loadedFor\) return;\s*loadedFor = slug;[\s\S]*?volunteering = null;/);
    expect(page).toContain('if (asked === slug) volunteering = data;');
  });
});

describe('the page calls the six endpoints and no other', () => {
  it('reads one, writes through four, and pages the list', () => {
    expect(apiCalls().sort()).toEqual([
      'DELETE nodes/${slug}/help/kinds/${kind.id}/volunteer',
      'GET nodes/${asked}/help/volunteering',
      // Three times: the first page, "More", and the counts read again
      // after an answer where the server counts people.
      'GET nodes/${slug}/help/volunteers',
      'GET nodes/${slug}/help/volunteers',
      'GET nodes/${slug}/help/volunteers',
      'POST nodes/${slug}/help/kinds/${kind.id}/volunteer/pause',
      'POST nodes/${slug}/help/volunteer-areas/${item.id}/answer',
      'PUT nodes/${slug}/help/kinds/${kind.id}/volunteer',
    ]);
  });

  it('shows the message the server sent', () => {
    for (const file of ['components/HelpVolunteerCard.svelte', 'components/HelpVolunteers.svelte']) {
      expect(shipped(file), file).toMatch(/showToast\(e\.message \|\| /);
    }
  });
});

describe('the ask is sent whole', () => {
  const card = shipped('components/HelpVolunteerCard.svelte');
  const lib = shipped('lib/helpVolunteer.js');

  it('builds every PUT with volunteerBody', () => {
    expect(card).toMatch(/method: 'PUT',\s*body,/);
    expect(card).toContain('put(volunteerBody(kind, draft, areas, member ? null : listed))');
    expect(card).toContain('put(volunteerBody(kind, draft, areas, member ? null : listed, true))');
    // The function, the save and asking again.
    expect(card.match(/put\(/g)).toHaveLength(3);
    expect(card.match(/put\(volunteerBody\(/g)).toHaveLength(2);
  });

  it('pauses by its own request, sending nothing of the ask', () => {
    expect(card).toContain("api(`nodes/${slug}/help/kinds/${kind.id}/volunteer/pause`, {");
    expect(card).toMatch(/method: 'POST',\s*body: \{ paused \},/);
  });

  it('puts every area, every answer and the listing choice in the body, unconditionally', () => {
    const body = lib.slice(lib.indexOf('export function volunteerBody'), lib.indexOf('export function waitingToAskAgain'));
    for (const key of ['area_ids:', 'answers:', 'question_id:', 'answer:', 'visible:']) {
      expect(body).toContain(key);
    }
    expect(body).not.toContain('paused');
    expect(body).not.toMatch(/\bif \(/);
  });

  it('offers a non-member the join sheet\'s listing choice, in its words', () => {
    expect(card).toMatch(/\{#if !member\}\s*<label class="lt-check">/);
    expect(card).toContain('List me publicly as a member');
    expect(card).toContain('{listingNote(publicMemberList)} Its admins and members see you either way.');
  });

  it('shows a declined area that waits as a line, and a closed or moved ask with only Pause and Step back', () => {
    // Each area is one line: a declined one that waits is its name, the
    // word and the day, where the others have a tick and their standing.
    expect(card).toMatch(/\{#if waitingToAskAgain\(mine, area\.id\)\}\s*<p class="area-line">/);
    expect(card).toContain("{', ask again after '}{stands.again}");
    expect(card).toContain('let rows = $derived(frozen || areas.length === 0 ? all : all.filter((r) => !listedNames.has(r.name)));');
    expect(card).toContain("{', ask again after '}{row.again}");
    expect(card).toContain('let frozen = $derived(closed || moved);');
    const frozen = card.slice(card.indexOf('{#if frozen}'), card.indexOf('{:else}', card.indexOf('{#if frozen}\n    {#if closed}')));
    expect(frozen).toMatch(/\{#if closed\}\s*<p class="lt-muted note">Not taking volunteers now\.<\/p>/);
    expect(frozen).toContain("{mine.paused ? 'Resume' : 'Pause'}");
    expect(frozen).toContain('label="Step back"');
    expect(frozen).not.toContain('<form');
    expect(frozen).not.toContain('type="submit"');
  });

  it('asks again on a patch with no areas only when the person says so', () => {
    expect(card).toContain('let offerAskAgain = $derived(!frozen && askAgainOffered(mine, areas));');
    expect(card).toContain('put(volunteerBody(kind, draft, areas, member ? null : listed, true))');
    expect(card).toMatch(/\{#if offerAskAgain\}\s*<button[^>]*onclick=\{askAgain\}>\s*Ask again/);
  });

  it('mirrors the answer limit in the field', () => {
    expect(card).toContain('maxlength={MAX_ANSWER}');
    expect(lib).toContain('export const MAX_ANSWER = 1000;');
  });

  it('confirms before stepping back', () => {
    expect(card).toMatch(/<ConfirmAction\s+label="Step back"\s+confirmLabel="Step back"\s+variant="danger"/);
    expect(card).toContain("api(`nodes/${slug}/help/kinds/${kind.id}/volunteer`, { method: 'DELETE' })");
  });

  it('renders stored text as text, never as HTML or an href', () => {
    for (const file of FILES.filter((f) => f.endsWith('.svelte'))) {
      expect(shipped(file), file).not.toContain('{@html');
    }
    expect(card).toContain('<p class="text">{kind.guidelines_volunteer}</p>');
    expect(source('components/HelpVolunteerCard.svelte')).toContain('white-space: pre-line;');
    // The one href on a row is the person's profile, built from the username.
    expect(shipped('components/HelpVolunteers.svelte')).toContain('return `/users/${encodeURIComponent(item.username)}`;');
  });

  it('shows a moved patch\'s own asks frozen, with no way to ask anew', () => {
    const section = shipped('components/HelpVolunteer.svelte');
    const moved = section.slice(section.indexOf('{:else if hasMoved}'), section.indexOf('{:else if volunteering.kinds.length === 0'));
    expect(moved).toContain('<p class="lt-muted">This patch has moved.</p>');
    expect(moved).toContain('{#each volunteering.mine as m (m.kind_id)}');
    expect(moved).toMatch(/<HelpVolunteerCard[\s\S]*?\bmoved\b[\s\S]*?\/>/);
    expect(moved).not.toContain('volunteering.kinds as kind');
  });

  it('offers no form to a banned viewer or on a moved patch, and tells a non-member once', () => {
    const section = shipped('components/HelpVolunteer.svelte');
    expect(section).toMatch(/\{#if viewer\.banned\}[\s\S]*?\{:else if hasMoved\}[\s\S]*?\{:else if volunteering\.kinds\.length === 0 && closedAsks\.length === 0\}/);
    expect(section).toMatch(/\{#if !viewer\.member && volunteering\.kinds\.length > 0\}\s*<p[^>]*>Once approved, you're a member of/);
    expect(section).toContain("You're banned from this patch, so you can't volunteer here.");
  });

  it('draws no area control where the patch keeps none', () => {
    expect(card).toMatch(/\{#if areas\.length > 0\}\s*<fieldset class="areas">/);
  });
});

describe('the coordinators\' list is paged', () => {
  const list = shipped('components/HelpVolunteers.svelte');

  it('reads next_cursor and carries it back', () => {
    expect(list).toContain("if (after) q.set('after', after);");
    expect(list).toContain("nextCursor = data?.next_cursor || '';");
    expect(list).toContain('query(which, nextCursor)');
  });

  it('asks by status and states both counts', () => {
    expect(list).toContain("const q = new URLSearchParams({ status: which, limit: String(PAGE) });");
    expect(list).toContain('`Waiting (${counts.pending})`');
    expect(list).toContain('`Approved (${counts.active})`');
  });

  it('confirms an approval that makes a member, and a decline that ends one', () => {
    expect(list).toContain("answerConfirm(item, 'approve')");
    expect(list).toContain("answerConfirm(item, 'decline')");
    expect(list).toContain("body: { answer: verdict },");
    expect(list).toContain("{card.is_member ? 'Member' : 'Not a member'}");
  });

  it('draws one card per person and help type, each area a row to answer', () => {
    expect(list).toContain('let cards = $derived(asksByPerson(items, volunteering?.areas));');
    expect(list).toContain('{#each cards as card (card.key)}');
    expect(list).toContain('{#each card.rows as item (item.id)}');
  });

  it('says on a waiting row that it was declined before', () => {
    expect(list).toContain('{#if item.declined_before}<span class="lt-tag">Declined before</span>{/if}');
  });
});

describe('the words are the glossary\'s', () => {
  const all = FILES.map(shipped).join('\n');

  it('uses them', () => {
    for (const phrase of ['Lend a hand', 'Before you lend a hand', 'Areas', 'Volunteers', 'Waiting', 'Approved', 'Declined']) {
      expect(all).toContain(phrase);
    }
  });

  it('says "kind of help" in no visible string, and asks with no exclamation or em dash', () => {
    expect(all).not.toMatch(/kinds? of help/i);
    expect(all).not.toMatch(/—/);
    expect(all).not.toMatch(/'[^'\n]*![^'\n]*'/);
  });
});
