import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { contactFields, contactLine, looksLikePhone, preferenceWords } from '../lib/helpContact.js';
import { volunteerBody, volunteerDraft, sameAsk, mineFromPayload } from '../lib/helpVolunteer.js';
import { emptyRequest, requestBody } from '../lib/helpRequests.js';

const shipped = (file) => readFileSync(resolve(process.cwd(), 'src', file), 'utf8');

describe('how a person says to reach them', () => {
  it('reads a phone number as one and an email as not', () => {
    expect(looksLikePhone('717 555 0142')).toBe(true);
    expect(looksLikePhone('(717) 555-0142, after 5')).toBe(true);
    expect(looksLikePhone('ruth@example.org')).toBe(false);
    expect(looksLikePhone('ruth1234567@example.org')).toBe(false);
    expect(looksLikePhone('555')).toBe(false);
    expect(looksLikePhone('')).toBe(false);
  });

  it('sends what was ticked only beside a phone number', () => {
    expect(contactFields(' 717 555 0142 ', true, false))
      .toEqual({ contact: '717 555 0142', contact_call: true, contact_text: false });
    expect(contactFields('ruth@example.org', true, true))
      .toEqual({ contact: 'ruth@example.org', contact_call: false, contact_text: false });
    expect(contactFields('', true, true)).toEqual({ contact: '', contact_call: false, contact_text: false });
  });

  it('says the preference in words, and nothing where none was given', () => {
    expect(preferenceWords(true, false)).toBe('Prefers a call');
    expect(preferenceWords(false, true)).toBe('Prefers a text');
    expect(preferenceWords(true, true)).toBe('Call or text');
    expect(preferenceWords(false, false)).toBe('');
    expect(contactLine({ contact: '717 555 0142', contact_call: true })).toBe('717 555 0142 · Prefers a call');
    expect(contactLine({ contact: 'ruth@example.org' })).toBe('ruth@example.org');
    expect(contactLine({ contact: '', contact_call: true })).toBe('');
    expect(contactLine(null)).toBe('');
  });
});

describe('a volunteer\'s contact line rides the whole ask', () => {
  const kind = { id: 'k', questions: [] };
  const mine = mineFromPayload({ kind_id: 'k', contact: '717 555 0188', contact_text: true, areas: [], answers: [] });

  it('starts from what is stored and is sent on every save', () => {
    const draft = volunteerDraft(kind, mine);
    expect(draft.contact).toBe('717 555 0188');
    expect(draft.contact_text).toBe(true);
    expect(volunteerBody(kind, draft)).toMatchObject({ contact: '717 555 0188', contact_call: false, contact_text: true });
    // Empty is sent as empty, which clears it.
    expect(volunteerBody(kind, { ...draft, contact: '' })).toMatchObject({ contact: '', contact_text: false });
  });

  it('counts as a change to save', () => {
    const draft = volunteerDraft(kind, mine);
    expect(sameAsk(kind, draft, mine)).toBe(true);
    expect(sameAsk(kind, { ...draft, contact: 'tom@example.org' }, mine)).toBe(false);
    expect(sameAsk(kind, { ...draft, contact_call: true }, mine)).toBe(false);
  });
});

describe('a request carries the preference with the contact', () => {
  it('for somebody who phoned, inside `for`', () => {
    const draft = { ...emptyRequest('enter'), kind_id: 'k', name: 'Hector', contact: '717 555 0167', contact_text: true, description: 'x' };
    expect(requestBody(draft).for).toEqual({ name: 'Hector', contact: '717 555 0167', contact_call: false, contact_text: true });
  });

  it('for a member, beside `contact`, and not at all when they gave none', () => {
    const draft = { ...emptyRequest('ask'), kind_id: 'k', contact: '717 555 0142', contact_call: true, description: 'x' };
    expect(requestBody(draft)).toMatchObject({ contact: '717 555 0142', contact_call: true, contact_text: false });
    const none = requestBody({ ...draft, contact: '' });
    expect('contact' in none).toBe(false);
    expect('contact_call' in none).toBe(false);
  });
});

describe('where the line is asked for and shown', () => {
  it('is one component on every form that asks', () => {
    expect(shipped('components/HelpRequestForm.svelte').match(/<HelpContactField/g)).toHaveLength(2);
    expect(shipped('components/HelpVolunteerCard.svelte')).toContain('<HelpContactField');
  });

  it('offers the account email by showing the address', () => {
    expect(shipped('components/HelpContactField.svelte')).toContain('Use my account email, {email}');
  });

  it('is drawn through contactLine wherever another person reads it', () => {
    expect(shipped('pages/PatchHelpRequest.svelte').match(/contactLine\(/g)).toHaveLength(3);
    expect(shipped('components/HelpVolunteers.svelte')).toContain('contactLine(card)');
  });

  it('confirms with "Mark completed"', () => {
    const page = shipped('pages/PatchHelpRequest.svelte');
    expect(page).toContain('Mark completed');
    expect(page).not.toContain('It was done');
  });
});
