/**
 * Patch Settings, Help: areas, kinds of help, their guidelines, questions
 * and coordinators
 * (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
 * decisions 2, 3, 5 and 8).
 *
 * There is no Svelte render library in this project, so the wiring is
 * asserted against the source text. The rules themselves (limits, the shape
 * of each body) are pure functions with tests of their own in
 * helpSettings.test.js.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { patchSettingsSections } from '../lib/patchWorkspace.js';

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
  'components/HelpSettings.svelte',
  'components/HelpAreasEditor.svelte',
  'components/HelpKindEditor.svelte',
  'components/HelpCoordinatorsEditor.svelte',
  'pages/PatchSettingsHelp.svelte',
  'lib/helpSettings.js',
];

const all = FILES.map(shipped).join('\n');

// Every `api(` call in the section: its path as written, and its method.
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

describe('the Help section is in Patch Settings', () => {
  it('is a section of a claimed patch and not of an unclaimed one', () => {
    const claimed = patchSettingsSections({ isUnclaimed: false });
    expect(claimed.find((s) => s.id === 'help')).toEqual({ id: 'help', label: 'Help' });
    expect(patchSettingsSections({ isUnclaimed: true }).map((s) => s.id)).not.toContain('help');
  });

  it('has a route the patch shell and the settings page both know', () => {
    expect(source('lib/appRoutes.js')).toContain("addRoute('/patches/:slug/settings/help', 'patchSettingsHelp');");
    expect(source('App.svelte')).toContain("'patchSettingsHelp'");
    const settings = source('pages/PatchSettings.svelte');
    expect(settings).toContain("import PatchSettingsHelp from './PatchSettingsHelp.svelte';");
    expect(settings).toContain("if (currentPath.endsWith('/help')) return 'help';");
    expect(settings).toMatch(/\{:else if activePage === 'help'\}\s*<PatchSettingsHelp \/>/);
  });

  it('is a component of its own, handed the patch by the page', () => {
    expect(shipped('pages/PatchSettingsHelp.svelte')).toMatch(/\{#key slug\}\s*<HelpSettings \{slug\} \{kindId\} \/>\s*\{\/key\}/);
  });

  it('gives a help type a page of its own under the section', () => {
    expect(source('lib/appRoutes.js')).toContain("addRoute('/patches/:slug/settings/help/:kind', 'patchSettingsHelpKind');");
    expect(source('App.svelte')).toContain("'patchSettingsHelpKind'");
    expect(source('pages/PatchSettings.svelte')).toContain("if (currentPath.includes('/settings/help/')) return 'help';");
    expect(shipped('pages/PatchSettingsHelp.svelte')).toContain("let kindId = $derived(getParams().kind || '');");
    const list = shipped('components/HelpSettings.svelte');
    expect(list).toContain('href="{base}/{kind.id}"');
    expect(list).toContain('navigate(`${base}/${made.id}`);');
  });

  it('keeps every file well under the size ceiling', () => {
    for (const file of FILES) {
      expect(source(file).split('\n').length, file).toBeLessThan(500);
    }
  });
});

describe('the section calls the six endpoints and no other', () => {
  it('reads once, and writes through the five doors', () => {
    expect(apiCalls().sort()).toEqual([
      'DELETE nodes/${slug}/help/kinds/${kind.id}',
      'GET nodes/${slug}/help',
      // The members list, for choosing a coordinator. Not one of the six.
      'GET nodes/${slug}/members',
      // Four times: the form, and each of the three switches.
      'PATCH nodes/${slug}/help/kinds/${kind.id}',
      'PATCH nodes/${slug}/help/kinds/${kind.id}',
      'PATCH nodes/${slug}/help/kinds/${kind.id}',
      'PATCH nodes/${slug}/help/kinds/${kind.id}',
      'POST nodes/${slug}/help/kinds',
      'PUT nodes/${slug}/help/areas',
      'PUT nodes/${slug}/help/kinds/${kind.id}/coordinators',
    ]);
  });

  it('searches the members on the server, since that list is paged', () => {
    expect(shipped('components/HelpCoordinatorsEditor.svelte'))
      .toContain('api(`nodes/${slug}/members?search=${encodeURIComponent(q)}&limit=8`)');
  });

  it('shows the message the server sent', () => {
    for (const file of ['components/HelpSettings.svelte', 'components/HelpAreasEditor.svelte', 'components/HelpKindEditor.svelte']) {
      expect(shipped(file), file).toMatch(/showToast\(e\.message \|\| /);
    }
  });

  it('says so quietly when the read is refused', () => {
    const src = shipped('components/HelpSettings.svelte');
    expect(src).toContain("trouble = e.status === 404 || e.status === 403 ? 'closed' : 'failed';");
    expect(src).toContain("Only this patch's admins can open this.");
    expect(src).toContain('{:else if !help.can_manage}');
  });
});

describe('the lists are saved whole', () => {
  it('puts the whole list of areas, built by the one function', () => {
    const src = shipped('components/HelpAreasEditor.svelte');
    // Saved as they are changed, and every save is the whole list: a row
    // not yet named is left out, and no row writes on its own.
    expect(src).toContain("api(`nodes/${slug}/help/areas`, { method: 'PUT', body: areasBody(named) })");
    expect(src.match(/\bapi\(/g)).toHaveLength(1);
    expect(src).toContain('if (saving || problem || sameAreas(named, stored)) return;');
    expect(src).toContain('onchange={save}');
  });

  it('asks before removing an area the patch keeps', () => {
    const src = shipped('components/HelpAreasEditor.svelte');
    expect(src).toContain("onclick={() => { if (area.id) removing = area.key; else remove(area); }}");
    expect(src).toContain('{#if removing === area.key}');
  });

  it('puts the whole set of coordinators, built by the one function', () => {
    // The kind's page saves them with the rest of the kind; the editor
    // only edits the page's draft and writes nothing itself.
    const src = shipped('components/HelpKindEditor.svelte');
    expect(src).toMatch(/api\(`nodes\/\$\{slug\}\/help\/kinds\/\$\{kind\.id\}\/coordinators`, \{\s*method: 'PUT',\s*body: coordinatorsBody\(rows, areas\),/);
    expect(src).toContain('bind:rows');
    expect(shipped('components/HelpCoordinatorsEditor.svelte')).not.toMatch(/method: '/);
  });

  it('asks before leaving a help type with something unsaved', () => {
    const src = shipped('components/HelpKindEditor.svelte');
    expect(src).toContain('setLeaveGuard((path) => {');
    expect(src).toContain("window.addEventListener('beforeunload', ask);");
    expect(shipped('stores/router.svelte.js')).toContain('if (leaveGuard && pathname !== currentPath && !leaveGuard(path)) return;');
  });

  it('never makes "Not sure" a row', () => {
    const src = shipped('components/HelpAreasEditor.svelte');
    expect(src).toContain('A person may provide "{NOT_SURE}" as their area');
    expect(src).not.toMatch(/name: NOT_SURE/);
    expect(shipped('lib/helpSettings.js')).toContain("export const NOT_SURE = 'Not sure';");
  });
});

describe('the kind form sends back every field', () => {
  const src = shipped('components/HelpKindEditor.svelte');

  it('saves through kindBody, with the stored switches', () => {
    expect(src).toMatch(/method: 'PATCH',\s*body: kindBody\(draft, kind\.active, kind\.volunteers_ask\),/);
  });

  it('binds every field the body carries', () => {
    for (const bound of [
      'bind:value={draft.name}',
      'bind:value={draft.description}',
      'bind:value={draft.guidelines_ask}',
      'bind:value={draft.guidelines_volunteer}',
      'bind:value={question.prompt}',
      'bind:checked={question.required}',
    ]) {
      expect(src).toContain(bound);
    }
  });

  it('builds a body with all seven keys and nothing conditional', () => {
    const lib = shipped('lib/helpSettings.js');
    const body = lib.slice(lib.indexOf('export function kindBody'), lib.indexOf('export function kindNameProblem'));
    for (const key of ['name:', 'description:', 'active:', 'volunteers_ask:', 'guidelines_ask:', 'guidelines_volunteer:', 'questions:']) {
      expect(body).toContain(key);
    }
    expect(body).not.toMatch(/\bif \(/);
  });

  it('moves the switch alone and leaves the form as typed', () => {
    expect(src).toMatch(/method: 'PATCH',\s*body: \{ active \},/);
    expect(src).toContain('onChanged({ ...kind, active: saved.active });');
  });

  it('moves the asking switch alone, and says once what it opens', () => {
    expect(src).toMatch(/method: 'PATCH',\s*body: \{ volunteers_ask \},/);
    expect(src).toContain('onChanged({ ...kind, volunteers_ask: saved.volunteers_ask });');
    expect(src).toContain('People can ask to volunteer');
    expect(src).toContain('Adds "Lend a Hand" to this patch\'s page. A coordinator\'s yes makes them a member.');
  });

  it('confirms before deleting', () => {
    expect(src).toMatch(/<ConfirmAction\s+label="Delete"\s+confirmLabel="Delete"\s+variant="danger"\s+onConfirm=\{remove\}/);
    expect(src).toContain("api(`nodes/${slug}/help/kinds/${kind.id}`, { method: 'DELETE' })");
  });

  it('mirrors the limits in the fields', () => {
    expect(src).toContain('maxlength={MAX_KIND_NAME}');
    expect(src).toContain('maxlength={MAX_KIND_DESCRIPTION}');
    expect(src.match(/maxlength=\{MAX_GUIDELINES\}/g)).toHaveLength(2);
    expect(src).toContain('maxlength={MAX_QUESTION_PROMPT}');
    expect(src).toContain('draft.questions.length < MAX_QUESTIONS');
    expect(shipped('components/HelpAreasEditor.svelte')).toContain('maxlength={MAX_AREA_NAME}');
    expect(shipped('components/HelpAreasEditor.svelte')).toContain('draft.length < MAX_AREAS');
    expect(shipped('components/HelpSettings.svelte')).toContain('help.kinds.length < MAX_KINDS');
    expect(shipped('components/HelpCoordinatorsEditor.svelte')).toContain('rows.length < MAX_COORDINATORS');
  });
});

describe('the words are the glossary\'s', () => {
  it('uses them', () => {
    for (const phrase of [
      'Help types',
      'Areas',
      'Coordinators',
      'Guidelines',
      'Before you ask',
      'Before you lend a hand',
      'lend a hand',
      'Every area',
    ]) {
      expect(all, phrase).toContain(phrase);
    }
  });

  it('labels the two guidelines with the two headings a person will read', () => {
    const src = shipped('components/HelpKindEditor.svelte');
    expect(src).toMatch(/Before you ask\s*<textarea[\s\S]{0,160}bind:value=\{draft\.guidelines_ask\}/);
    expect(src).toMatch(/Before you lend a hand\s*<textarea[\s\S]{0,160}bind:value=\{draft\.guidelines_volunteer\}/);
    expect(src).toContain("Who it is for and what you'll do");
  });

  it('uses none of the words CONTEXT.md sets aside', () => {
    const avoided = [
      // Ask for a hand, Lend a hand
      'request help', 'get help', 'handwork', 'many hands',
      // Help request
      'ticket', 'task', 'job', 'errand',
      // Kind of help
      'request type', 'category', 'categories', 'service', 'services', 'program', 'programs', 'committee',
      // Recipient
      'requester', 'client', 'customer', 'beneficiary',
      // Coordinator
      'dispatcher', 'moderator', 'manager', 'organizer', 'lead', 'leads', 'captain', 'ambassador', 'steward',
      // Area
      'zone', 'zones', 'district', 'ward', 'precinct', 'region', 'regions', 'neighborhood', 'location', 'locations',
      // Volunteer
      'helper', 'helpers', 'driver', 'responder', 'provider', 'worker',
      // Guidelines
      'expectations', 'terms', 'rules', 'policy', 'waiver', 'release', 'agreement',
    ];
    for (const file of FILES) {
      const src = shipped(file).toLowerCase();
      for (const word of avoided) {
        expect(new RegExp(`\\b${word}\\b`).test(src), `${file} says "${word}"`).toBe(false);
      }
    }
  });

  it('promises nothing a later slice has not built', () => {
    for (const word of ['match', 'matches', 'occasion', 'clearance', 'on call', 'alert', 'public page', 'help page', 'sign']) {
      expect(new RegExp(`\\b${word}\\b`, 'i').test(all), word).toBe(false);
    }
  });

  it('keeps the copy plain', () => {
    for (const file of FILES) {
      const src = shipped(file);
      expect(src, file).not.toContain('\u2014');
      // No exclamation mark in anything a person reads: every one in these
      // files is a negation in code.
      expect(src.replace(/!==?|!!|!\w|!\(/g, ''), file).not.toContain('!');
    }
  });
});

describe('saves that could cross', () => {
  it('keeps only the latest read of the setup', () => {
    const settings = shipped('components/HelpSettings.svelte');
    expect(settings).toContain('const mine = ++asked;');
    expect(settings).toContain('if (mine !== asked) return;');
  });

  it('holds Save while the switch is saving, and the switch while Save is', () => {
    const editor = shipped('components/HelpKindEditor.svelte');
    expect(editor).toContain('disabled={saving || switching || switchingAsks || switchingRequests || !changed || !!problem}');
    expect(editor).toContain('disabled={switchingRequests || saving}');
    expect(editor).toContain('disabled={switching || saving}');
    expect(editor).toContain('disabled={switchingAsks || saving}');
  });
});
